// One script for every step of the module (input.step says which).
var API = 'https://graph.microsoft.com/v1.0';

function call(input, method, path, opt) {
  opt = opt || {};
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (opt.query) req.query = opt.query;
  if (opt.body) req.body = opt.body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Excel answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body && typeof r.body === 'object' ? r.body : {};
}
function segments(path) {
  return String(path).split('/').filter(function (s) { return s !== ''; }).map(encodeURIComponent).join('/');
}
// Ids look like 01ABC... (work or school) or ABC123!456 (personal); anything else is a path.
function isId(v) { return /^[A-Za-z0-9]+![A-Za-z0-9.]+$/.test(v) || /^[0-9A-Z]{30,}$/.test(v); }
// The workbook in the API, from what the person has: a path from the top of
// the drive, an id, or a sharing link (which is looked up first).
function workbook(input, v) {
  v = String(v === undefined || v === null ? '' : v).trim();
  if (v === '') throw new Error('say which workbook: its path, its id or a sharing link');
  if (/^https:\/\//i.test(v)) {
    var it = call(input, 'GET', '/shares/u!' + $h.base64url(v) + '/driveItem', { query: { $select: 'id,parentReference' } });
    var drive = (it.parentReference || {}).driveId;
    if (!drive || !it.id) throw new Error('the link does not lead to a file of a drive');
    return '/drives/' + encodeURIComponent(drive) + '/items/' + encodeURIComponent(it.id) + '/workbook';
  }
  if (v.charAt(0) !== '/' && isId(v)) return '/me/drive/items/' + encodeURIComponent(v) + '/workbook';
  return '/me/drive/root:/' + segments(v) + ':/workbook';
}
function part(s) { return encodeURIComponent(String(s).trim()).replace(/'/g, '%27'); }
// "Orders!A2:C2" names its sheet; "A2:C2" is of the sheet of the settings.
function place(p) {
  var sheet = String(p.sheet || 'Sheet1'), range = String(p.range || '').trim();
  var cut = range.lastIndexOf('!');
  if (cut > 0) { sheet = range.slice(0, cut).replace(/^'|'$/g, ''); range = range.slice(cut + 1); }
  return { sheet: '/worksheets/' + part(sheet), range: range };
}
function rangeOf(address) { return "/range(address='" + encodeURIComponent(address) + "')"; }
function colIndex(s) {
  var n = 0;
  s = s.toUpperCase();
  for (var i = 0; i < s.length; i++) n = n * 26 + (s.charCodeAt(i) - 64);
  return n - 1;
}
function colName(i) {
  var s = '';
  for (i = i + 1; i > 0; i = Math.floor((i - 1) / 26)) s = String.fromCharCode(65 + ((i - 1) % 26)) + s;
  return s;
}
// Where a range starts and ends, out of an address such as Sheet1!B3:D10.
function corner(address) {
  var m = String(address || '').split('!').pop().replace(/\$/g, '').match(/^([A-Za-z]+)(\d+)(?::[A-Za-z]+(\d+))?$/);
  return m ? { col: colIndex(m[1]), row: Number(m[2]), last: Number(m[3] || m[2]) } : { col: 0, row: 1, last: 1 };
}
function cell(v) { return v === undefined || v === null ? '' : v; }
function json(v, what) {
  if (typeof v === 'string') {
    try { v = JSON.parse(v); } catch (e) { throw new Error(what + ' is not valid JSON'); }
  }
  return v;
}
// An object as cells in the order of the header; a list as it is.
function cellsFor(row, header, where) {
  if (Array.isArray(row)) return row;
  var names = header.map(function (h) { return String(cell(h)); });
  var unknown = Object.keys(row || {}).filter(function (k) { return names.indexOf(k) < 0; });
  if (unknown.length) throw new Error(where + ' has no column named ' + unknown.join(', ') + ' (its columns: ' + names.join(', ') + ')');
  return names.map(function (k) { return cell(row[k]); });
}

function execute(input) {
  var p = input.params, book = workbook(input, p.file);
  if (input.step === 'listSheets') {
    return (call(input, 'GET', book + '/worksheets', { query: { $select: 'id,name,position,visibility' } }).value || []).map(function (s) {
      return { id: s.id, name: s.name, position: s.position, hidden: !!s.visibility && s.visibility !== 'Visible' };
    });
  }
  if (input.step === 'listTables') {
    return (call(input, 'GET', book + '/tables', { query: { $select: 'id,name,showHeaders' } }).value || []).map(function (t) {
      return { id: t.id, name: t.name, header: t.showHeaders !== false };
    });
  }
  var at = place(p), table = String(p.table || '').trim();
  if (input.step === 'readRows') {
    var from = table ? '/tables/' + part(table) + '/range' : at.sheet + (at.range ? rangeOf(at.range) : '/usedRange(valuesOnly=true)');
    var got = call(input, 'GET', book + from, { query: { $select: 'address,values' } });
    var v = got.values || [], first = corner(got.address).row;
    if (!p.header) return v.map(function (r, i) { return { row: first + i, values: r }; });
    var h = v[0] || [];
    return v.slice(1).map(function (r, i) {
      var o = { row: first + i + 1 };
      h.forEach(function (k, j) { if (cell(k) !== '') o[String(k)] = cell(r[j]); });
      return o;
    });
  }
  if (input.step === 'addRow') {
    var row = json(p.row, 'the row');
    if (!row || typeof row !== 'object') throw new Error('the row must be an object of column name and value, or a list of cells');
    if (table) {
      var head = Array.isArray(row) ? [] : (call(input, 'GET', book + '/tables/' + part(table) + '/headerRowRange', { query: { $select: 'values' } }).values || [[]])[0] || [];
      var cells = cellsFor(row, head, 'the table');
      var added = call(input, 'POST', book + '/tables/' + part(table) + '/rows', { body: { values: [cells] } });
      return { table: table, index: added.index, cells: cells.length };
    }
    var used = call(input, 'GET', book + at.sheet + '/usedRange(valuesOnly=true)', { query: { $select: 'address,values' } });
    var vals = used.values || [], c = corner(used.address);
    var empty = vals.length === 0 || (vals.length === 1 && vals[0].length <= 1 && cell(vals[0][0]) === '');
    var lines;
    if (empty) {
      // A sheet with nothing in it gets the column names first.
      lines = Array.isArray(row) ? [row] : [Object.keys(row), Object.keys(row).map(function (k) { return cell(row[k]); })];
      c = { col: 0, row: 1, last: 0 };
    } else {
      lines = [cellsFor(row, vals[0] || [], 'the sheet')];
    }
    if (!lines[0].length) throw new Error('the row has no cells');
    var start = c.last + 1;
    var address = colName(c.col) + start + ':' + colName(c.col + lines[0].length - 1) + (start + lines.length - 1);
    var done = call(input, 'PATCH', book + at.sheet + rangeOf(address), { body: { values: lines } });
    return { range: done.address || address, cells: done.cellCount || lines.length * lines[0].length };
  }
  if (!at.range) throw new Error('say which range, for example A2:C2');
  if (input.step === 'updateRange') {
    var values = json(p.values, 'the values');
    if (!Array.isArray(values) || !values.every(Array.isArray)) throw new Error('values must be a list of rows, each a list of cells');
    var upd = call(input, 'PATCH', book + at.sheet + rangeOf(at.range), { body: { values: values } });
    return { range: upd.address || at.range, cells: upd.cellCount };
  }
  // clearRange
  call(input, 'POST', book + at.sheet + rangeOf(at.range) + '/clear', { body: { applyTo: 'Contents' } });
  return { range: at.range };
}
