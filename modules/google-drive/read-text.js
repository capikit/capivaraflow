// The drive's own documents have no bytes: they are exported as text.
var EXPORT = {
  'application/vnd.google-apps.document': 'text/plain',
  'application/vnd.google-apps.spreadsheet': 'text/csv',
  'application/vnd.google-apps.presentation': 'text/plain'
};
function call(input, req) {
  req.headers = { Authorization: 'Bearer ' + input.credential.accessToken };
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Google Drive answered ' + r.status + ': ' + JSON.stringify(r.body).slice(0, 300));
  return r.body;
}
function execute(input) {
  var base = 'https://www.googleapis.com/drive/v3/files/' + input.params.id;
  var f = call(input, { method: 'GET', url: base, query: { fields: 'id,name,mimeType', supportsAllDrives: 'true' } });
  var as = EXPORT[f.mimeType];
  var body = as ? call(input, { method: 'GET', url: base + '/export', query: { mimeType: as } })
    : call(input, { method: 'GET', url: base, query: { alt: 'media', supportsAllDrives: 'true' } });
  return { id: f.id, name: f.name, type: f.mimeType, text: typeof body === 'string' ? body : JSON.stringify(body) };
}
