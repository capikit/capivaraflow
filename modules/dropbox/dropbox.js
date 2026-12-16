// One script for every step of the module (input.step says which).
var API = 'https://api.dropboxapi.com/2/', CONTENT = 'https://content.dropboxapi.com/2/';

// A path as Dropbox wants it: empty for the top folder, otherwise starting with a slash (ids pass as they are).
function pathOf(v) {
  var s = String(v === null || v === undefined ? '' : v).trim();
  if (/^(id|rev|ns):/.test(s)) return s;
  s = s.replace(/\/+$/, '');
  return s === '' ? '' : (s.charAt(0) === '/' ? s : '/' + s);
}
function need(path, what) {
  if (!path) throw new Error('give the path of the ' + what);
  return path;
}
function fail(r) {
  var b = r.body;
  throw new Error('Dropbox answered ' + r.status + ': ' + ((b && b.error_summary) || (typeof b === 'string' ? b : JSON.stringify(b)).slice(0, 300)));
}
function call(input, path, body) {
  var r = http.request({ method: 'POST', url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken }, body: body });
  if (r.status >= 400) fail(r);
  return r.body || {};
}
// The settings of a content request travel in a header, which takes plain ASCII only.
function arg(o) {
  return JSON.stringify(o).replace(/[\u007f-￿]/g, function (c) { return '\\u' + ('000' + c.charCodeAt(0).toString(16)).slice(-4); });
}
function entry(e) {
  e = e || {};
  return { id: e.id, name: e.name, path: e.path_display, folder: e['.tag'] === 'folder', size: Number(e.size || 0), changedAt: e.server_modified || '' };
}

function execute(input) {
  var p = input.params, auth = 'Bearer ' + input.credential.accessToken;
  if (input.step === 'list') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 5000)), out = [];
    var res = call(input, 'files/list_folder', { path: pathOf(p.path), recursive: !!p.recursive, limit: Math.min(want, 2000) });
    for (;;) {
      (res.entries || []).forEach(function (e) { out.push(entry(e)); });
      if (!res.has_more || out.length >= want) break;
      res = call(input, 'files/list_folder/continue', { cursor: res.cursor });
    }
    return out.slice(0, want);
  }
  if (input.step === 'read') {
    var r = http.request({ method: 'POST', url: CONTENT + 'files/download', headers: { Authorization: auth, 'Dropbox-API-Arg': arg({ path: need(pathOf(p.path), 'file') }) } });
    if (r.status >= 400) fail(r);
    var meta = {};
    try { meta = JSON.parse(r.headers['dropbox-api-result'] || '{}'); } catch (e) { meta = {}; }
    var got = entry(meta);
    return { id: got.id, name: got.name, path: got.path, size: got.size, changedAt: got.changedAt, text: typeof r.body === 'string' ? r.body : JSON.stringify(r.body) };
  }
  if (input.step === 'write') {
    var how = { path: need(pathOf(p.path), 'file'), mode: p.ifExists === 'replace' ? 'overwrite' : 'add', autorename: p.ifExists === 'keep', mute: false };
    var w = http.request({
      method: 'POST', url: CONTENT + 'files/upload',
      headers: { Authorization: auth, 'Dropbox-API-Arg': arg(how), 'Content-Type': 'application/octet-stream' },
      body: String(p.text === null || p.text === undefined ? '' : p.text)
    });
    if (w.status >= 400) fail(w);
    var saved = entry(w.body);
    return { id: saved.id, name: saved.name, path: saved.path, size: saved.size, changedAt: saved.changedAt };
  }
  if (input.step === 'createFolder') {
    var made = entry((call(input, 'files/create_folder_v2', { path: need(pathOf(p.path), 'folder'), autorename: false }).metadata));
    return { id: made.id, name: made.name, path: made.path };
  }
  if (input.step === 'remove') {
    var gone = entry((call(input, 'files/delete_v2', { path: need(pathOf(p.path), 'file or folder') }).metadata));
    return { id: gone.id, name: gone.name, path: gone.path, deleted: true };
  }
  // share: a file or folder has one link; when it already exists the service says so and it is read instead.
  var path = need(pathOf(p.path), 'file or folder');
  var s = http.request({ method: 'POST', url: API + 'sharing/create_shared_link_with_settings', headers: { Authorization: auth }, body: { path: path } });
  var link = s.body || {};
  if (s.status >= 400) {
    var err = (s.body && s.body.error) || {};
    if (err['.tag'] !== 'shared_link_already_exists') fail(s);
    link = (err.shared_link_already_exists && err.shared_link_already_exists.metadata) ||
      (call(input, 'sharing/list_shared_links', { path: path, direct_only: true }).links || [])[0] || {};
  }
  return { url: link.url, id: link.id, name: link.name, path: link.path_lower || path };
}
