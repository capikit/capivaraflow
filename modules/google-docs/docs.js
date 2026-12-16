// One script for every step of the module (input.step says which).
var API = 'https://docs.googleapis.com/v1/documents';

function call(input, method, path, opt) {
  opt = opt || {};
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (opt.query) req.query = opt.query;
  if (opt.body) req.body = opt.body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Google Docs answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body && typeof r.body === 'object' ? r.body : {};
}
// An id out of an address (.../document/d/<id>/edit) or as given.
function idOf(v) {
  var m = String(v || '').match(/\/d\/([\w-]+)/);
  return m ? m[1] : String(v || '').trim();
}
function urlOf(id) { return 'https://docs.google.com/document/d/' + id + '/edit'; }
// The text of the pieces of a document: paragraphs as they are, tables with
// a tab between cells and a line per row.
function textOf(content) {
  return (content || []).map(function (el) {
    if (el.paragraph) {
      return (el.paragraph.elements || []).map(function (e) { return (e.textRun && e.textRun.content) || ''; }).join('');
    }
    if (el.table) {
      return (el.table.tableRows || []).map(function (row) {
        return (row.tableCells || []).map(function (c) { return textOf(c.content).replace(/\n+$/, ''); }).join('\t');
      }).join('\n') + '\n';
    }
    if (el.tableOfContents) return textOf(el.tableOfContents.content);
    return '';
  }).join('');
}
function update(input, id, requests) {
  return call(input, 'POST', '/' + id + ':batchUpdate', { body: { requests: requests } });
}

function execute(input) {
  var p = input.params;
  if (input.step === 'createDocument') {
    var made = call(input, 'POST', '', { body: { title: String(p.title || '') } });
    if (p.text && made.documentId) update(input, made.documentId, [{ insertText: { location: { index: 1 }, text: String(p.text) } }]);
    return { id: made.documentId, title: made.title, url: made.documentId ? urlOf(made.documentId) : '' };
  }
  var id = idOf(p.document);
  if (input.step === 'readText') {
    var doc = call(input, 'GET', '/' + id, { query: { fields: 'documentId,title,body' } });
    return { id: doc.documentId || id, title: doc.title || '', text: textOf((doc.body || {}).content).replace(/\n$/, ''), url: urlOf(doc.documentId || id) };
  }
  if (input.step === 'appendText') {
    var text = (p.newLine ? '\n' : '') + String(p.text || '');
    if (text === '') throw new Error('there is no text to add');
    update(input, id, [{ insertText: { endOfSegmentLocation: {}, text: text } }]);
    return { id: id, url: urlOf(id), added: text.length };
  }
  // replaceText
  var values = p.values;
  if (typeof values === 'string') {
    try { values = JSON.parse(values); } catch (e) { throw new Error('the replacements are not valid JSON'); }
  }
  var keys = Object.keys(values && typeof values === 'object' && !Array.isArray(values) ? values : {}).filter(function (k) { return k !== ''; });
  if (!keys.length) throw new Error('give an object of the text to look for and the text to put in its place');
  var res = update(input, id, keys.map(function (k) {
    var v = values[k];
    return { replaceAllText: { containsText: { text: k, matchCase: !!p.matchCase }, replaceText: v === null || v === undefined ? '' : String(v) } };
  }));
  var changes = 0;
  (res.replies || []).forEach(function (r) { changes += ((r || {}).replaceAllText || {}).occurrencesChanged || 0; });
  return { id: id, url: urlOf(id), changes: changes };
}
