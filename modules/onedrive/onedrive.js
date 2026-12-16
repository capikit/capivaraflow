// One script for every step of the module (input.step says which).
var API = 'https://graph.microsoft.com/v1.0';

function ask(input, method, url, opt) {
  opt = opt || {};
  var req = { method: method, url: url.indexOf('https://') === 0 ? url : API + url, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (opt.type) req.headers['Content-Type'] = opt.type;
  if (opt.query) req.query = opt.query;
  if (opt.body !== undefined) req.body = opt.body;
  return http.request(req);
}
function fail(r) {
  return new Error('OneDrive answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
}
function call(input, method, url, opt) {
  var r = ask(input, method, url, opt);
  if (r.status >= 400) throw fail(r);
  return r.body;
}
function segments(path) {
  return String(path).split('/').filter(function (s) { return s !== ''; }).map(encodeURIComponent).join('/');
}
// Ids look like 01ABC... (work or school) or ABC123!456 (personal); anything else is a path.
function isId(v) { return /^[A-Za-z0-9]+![A-Za-z0-9.]+$/.test(v) || /^[0-9A-Z]{30,}$/.test(v); }
// Where an item is in the API, from what the person has: a path from the
// top of the drive, an id, or a sharing link (which is looked up first).
function ref(input, v) {
  v = String(v === undefined || v === null ? '' : v).trim();
  if (v === '' || v === '/') return '/me/drive/root';
  if (/^https:\/\//i.test(v)) {
    var it = call(input, 'GET', '/shares/u!' + $h.base64url(v) + '/driveItem', { query: { $select: 'id,parentReference' } }) || {};
    var drive = (it.parentReference || {}).driveId;
    if (!drive || !it.id) throw new Error('the link does not lead to a file or folder of a drive');
    return '/drives/' + encodeURIComponent(drive) + '/items/' + encodeURIComponent(it.id);
  }
  if (v.charAt(0) !== '/' && isId(v)) return '/me/drive/items/' + encodeURIComponent(v);
  return '/me/drive/root:/' + segments(v) + ':';
}
// A name inside a folder.
function child(folder, name) {
  var n = encodeURIComponent(String(name).replace(/^\/+|\/+$/g, ''));
  if (folder === '/me/drive/root') return '/me/drive/root:/' + n + ':';
  if (folder.charAt(folder.length - 1) === ':') return folder.slice(0, -1) + '/' + n + ':';
  return folder + ':/' + n + ':';
}
function shape(f) {
  var parent = String((f.parentReference || {}).path || '').replace(/^.*?root:/, '');
  try { parent = decodeURIComponent(parent); } catch (e) { /* kept as it came */ }
  return {
    id: f.id, name: f.name, folder: !!f.folder, type: (f.file || {}).mimeType || '', size: Number(f.size || 0),
    changedAt: f.lastModifiedDateTime || '', url: f.webUrl || '', path: f.name ? parent + '/' + f.name : ''
  };
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listFiles') {
    var want = Math.max(1, Math.min(Number(p.limit) || 50, 1000)), out = [];
    var folder = ref(input, p.folder), words = String(p.name || '').trim();
    var next = folder + (words ? "/search(q='" + encodeURIComponent(words.replace(/'/g, "''")) + "')" : '/children');
    var q = { $top: String(Math.min(want, 200)), $select: 'id,name,size,lastModifiedDateTime,webUrl,folder,file,parentReference' };
    while (next && out.length < want) {
      var page = call(input, 'GET', next, q ? { query: q } : {}) || {};
      (page.value || []).forEach(function (f) { if (out.length < want) out.push(shape(f)); });
      next = page['@odata.nextLink'];
      q = null; // the address of the next page already carries it
    }
    return out;
  }
  if (input.step === 'readText') {
    var at = ref(input, p.file);
    var f = call(input, 'GET', at, { query: { $select: 'id,name,size,file,folder' } }) || {};
    if (f.folder) throw new Error(f.name + ' is a folder');
    var body = call(input, 'GET', at + '/content');
    return { id: f.id, name: f.name, type: (f.file || {}).mimeType || '', size: Number(f.size || 0), text: typeof body === 'string' ? body : JSON.stringify(body) };
  }
  if (input.step === 'createText') {
    var q2 = {};
    q2['@microsoft.graph.conflictBehavior'] = p.exists || 'rename';
    var made = call(input, 'PUT', child(ref(input, p.folder), p.name) + '/content',
      { query: q2, type: (p.mime || 'text/plain') + '; charset=utf-8', body: String(p.text === undefined || p.text === null ? '' : p.text) }) || {};
    return { id: made.id, name: made.name, url: made.webUrl, size: Number(made.size || 0) };
  }
  if (input.step === 'createFolder') {
    var parent = ref(input, p.parent), name = String(p.name || '').trim();
    var body2 = { name: name, folder: {} };
    body2['@microsoft.graph.conflictBehavior'] = 'fail';
    var r = ask(input, 'POST', parent + '/children', { body: body2 });
    var created = true, d = r.body || {};
    if (r.status === 409) {
      d = call(input, 'GET', child(parent, name), { query: { $select: 'id,name,webUrl,folder' } }) || {};
      if (!d.folder) throw new Error('a file named ' + name + ' is already there');
      created = false;
    } else if (r.status >= 400) throw fail(r);
    return { id: d.id, name: d.name, url: d.webUrl, created: created };
  }
  if (input.step === 'share') {
    var link = call(input, 'POST', ref(input, p.file) + '/createLink', { body: { type: p.role || 'view', scope: p.who || 'anonymous' } }) || {};
    var l = link.link || {};
    return { id: link.id, url: l.webUrl, role: l.type, who: l.scope };
  }
  // trash
  call(input, 'DELETE', ref(input, p.file));
  return { file: String(p.file), deleted: true };
}
