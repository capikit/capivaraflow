// Adds a row. An object is matched to the header row, so columns may come in
// any order; a list is written as it is.
function execute(input) {
  var p = input.params;
  var m = String(p.spreadsheet).match(/\/d\/([\w-]+)/);
  var base = 'https://sheets.googleapis.com/v4/spreadsheets/' + (m ? m[1] : p.spreadsheet) + '/values/';
  var auth = { Authorization: 'Bearer ' + input.credential.accessToken };
  var row = p.row;
  if (typeof row === 'string') row = JSON.parse(row);
  var cells = row;
  if (!Array.isArray(row)) {
    var h = http.request({ method: 'GET', url: base + encodeURIComponent(p.sheet + '!1:1'), headers: auth });
    if (h.status >= 400) throw new Error('Google Sheets answered ' + h.status + ': ' + JSON.stringify(h.body).slice(0, 300));
    var header = (h.body.values || [[]])[0] || [];
    var unknown = Object.keys(row).filter(function (k) { return header.indexOf(k) < 0; });
    if (unknown.length) throw new Error('the sheet has no column named ' + unknown.join(', ') + ' (its columns: ' + header.join(', ') + ')');
    cells = header.map(function (k) { return row[k] === undefined || row[k] === null ? '' : row[k]; });
  }
  var r = http.request({
    method: 'POST', url: base + encodeURIComponent(p.sheet) + ':append', headers: auth,
    query: { valueInputOption: 'USER_ENTERED', insertDataOption: 'INSERT_ROWS' }, body: { values: [cells] }
  });
  if (r.status >= 400) throw new Error('Google Sheets answered ' + r.status + ': ' + JSON.stringify(r.body).slice(0, 300));
  var u = r.body.updates || {};
  return { range: u.updatedRange, cells: u.updatedCells };
}
