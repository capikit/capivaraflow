// One request carries the file's description and its text (a multipart body).
function execute(input) {
  var p = input.params;
  var meta = { name: p.name };
  if (p.folder) meta.parents = [p.folder];
  var mark = 'capivaraflow' + $h.uuid().replace(/-/g, '');
  var body = '--' + mark + '\r\nContent-Type: application/json; charset=UTF-8\r\n\r\n' + JSON.stringify(meta) +
    '\r\n--' + mark + '\r\nContent-Type: ' + (p.mime || 'text/plain') + '; charset=UTF-8\r\n\r\n' + String(p.text || '') +
    '\r\n--' + mark + '--';
  var r = http.request({
    method: 'POST', url: 'https://www.googleapis.com/upload/drive/v3/files',
    query: { uploadType: 'multipart', supportsAllDrives: 'true', fields: 'id,name,webViewLink' },
    headers: { Authorization: 'Bearer ' + input.credential.accessToken, 'Content-Type': 'multipart/related; boundary=' + mark },
    body: body
  });
  if (r.status >= 400) throw new Error('Google Drive answered ' + r.status + ': ' + JSON.stringify(r.body).slice(0, 300));
  return { id: r.body.id, name: r.body.name, url: r.body.webViewLink };
}
