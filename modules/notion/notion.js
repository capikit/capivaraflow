// One script for every step of the module (input.step says which).
var API = 'https://api.notion.com/v1/';

function call(input, method, path, body) {
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.token, 'Notion-Version': '2022-06-28' } };
  if (body) req.body = body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Notion answered ' + r.status + ': ' + ((r.body && r.body.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body;
}
// An id out of an address (the 32 letters and digits at its end) or as given.
function idOf(v) {
  var s = String(v || '').split('?')[0].replace(/-/g, '');
  var m = s.match(/([0-9a-f]{32})\/?$/i);
  return m ? m[1] : String(v || '').trim();
}
function plainText(rich) { return (rich || []).map(function (t) { return t.plain_text || (t.text && t.text.content) || ''; }).join(''); }
// A property as a plain value.
function plain(p) {
  if (!p) return null;
  var v = p[p.type];
  switch (p.type) {
    case 'title': case 'rich_text': return plainText(v);
    case 'number': case 'checkbox': case 'url': case 'email': case 'phone_number': return v;
    case 'select': case 'status': return v ? v.name : '';
    case 'multi_select': return (v || []).map(function (o) { return o.name; });
    case 'date': return v ? (v.end ? { start: v.start, end: v.end } : v.start) : '';
    case 'people': return (v || []).map(function (u) { return u.name || u.id; });
    case 'relation': return (v || []).map(function (r) { return r.id; });
    case 'files': return (v || []).map(function (f) { return (f.file && f.file.url) || (f.external && f.external.url) || f.name; });
    case 'formula': return v ? v[v.type] : null;
    case 'created_time': case 'last_edited_time': return v;
    case 'unique_id': return v ? (v.prefix ? v.prefix + '-' : '') + v.number : '';
    case 'rollup': return v ? (v.type === 'array' ? (v.array || []).map(plain) : v[v.type]) : null;
  }
  return null;
}
function shape(page) {
  var o = { id: page.id, url: page.url, createdAt: page.created_time, changedAt: page.last_edited_time };
  var props = page.properties || {};
  Object.keys(props).forEach(function (k) { o[k] = plain(props[k]); });
  return o;
}
function rich(s) { return [{ type: 'text', text: { content: String(s).slice(0, 2000) } }]; }
// A plain value as the property type the database declares.
function typed(type, v) {
  switch (type) {
    case 'title': return { title: rich(v) };
    case 'rich_text': return { rich_text: rich(v) };
    case 'number': return { number: v === '' || v === null ? null : Number(v) };
    case 'checkbox': return { checkbox: v === true || v === 'true' || v === 1 };
    case 'select': return { select: v ? { name: String(v) } : null };
    case 'status': return { status: v ? { name: String(v) } : null };
    case 'multi_select': return { multi_select: (Array.isArray(v) ? v : String(v).split(',')).map(function (x) { return { name: String(x).trim() }; }).filter(function (x) { return x.name; }) };
    case 'date': return { date: v ? (typeof v === 'object' ? { start: v.start, end: v.end || null } : { start: String(v) }) : null };
    case 'url': return { url: v ? String(v) : null };
    case 'email': return { email: v ? String(v) : null };
    case 'phone_number': return { phone_number: v ? String(v) : null };
    case 'relation': return { relation: (Array.isArray(v) ? v : [v]).map(function (x) { return { id: idOf(x) }; }) };
    case 'people': return { people: (Array.isArray(v) ? v : [v]).map(function (x) { return { id: String(x) }; }) };
  }
  throw new Error('a property of type ' + type + ' cannot be written');
}
function convert(schema, values) {
  if (typeof values === 'string') values = JSON.parse(values);
  var out = {};
  Object.keys(values || {}).forEach(function (k) {
    if (!schema[k]) throw new Error('there is no property named ' + k + ' (the properties: ' + Object.keys(schema).join(', ') + ')');
    out[k] = typed(schema[k].type, values[k]);
  });
  return out;
}
function paragraphs(text) {
  return String(text || '').split(/\r?\n/).filter(function (l) { return l.trim() !== ''; }).slice(0, 100).map(function (l) {
    return { object: 'block', type: 'paragraph', paragraph: { rich_text: rich(l) } };
  });
}
function blockText(b) {
  var v = b[b.type] || {};
  return v.rich_text ? plainText(v.rich_text) : '';
}

function execute(input) {
  var p = input.params;
  if (input.step === 'createEntry') {
    var db = call(input, 'GET', 'databases/' + idOf(p.database));
    var body = { parent: { database_id: db.id }, properties: convert(db.properties, p.values) };
    if (p.text) body.children = paragraphs(p.text);
    var made = call(input, 'POST', 'pages', body);
    return { id: made.id, url: made.url };
  }
  if (input.step === 'queryDatabase') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 1000)), out = [], cursor = null;
    while (out.length < want) {
      var q = { page_size: Math.min(100, want - out.length) };
      if (p.filter && typeof p.filter === 'object' && Object.keys(p.filter).length) q.filter = p.filter;
      if (p.sortBy) q.sorts = [{ property: p.sortBy, direction: p.descending ? 'descending' : 'ascending' }];
      if (cursor) q.start_cursor = cursor;
      var res = call(input, 'POST', 'databases/' + idOf(p.database) + '/query', q);
      (res.results || []).forEach(function (pg) { out.push(shape(pg)); });
      if (!res.has_more) break;
      cursor = res.next_cursor;
    }
    return out;
  }
  if (input.step === 'updateEntry') {
    var page = call(input, 'GET', 'pages/' + idOf(p.page));
    var done = call(input, 'PATCH', 'pages/' + page.id, { properties: convert(page.properties, p.values) });
    return shape(done);
  }
  if (input.step === 'appendText') {
    var kids = paragraphs(p.text);
    call(input, 'PATCH', 'blocks/' + idOf(p.page) + '/children', { children: kids });
    return { id: idOf(p.page), paragraphs: kids.length };
  }
  if (input.step === 'getPage') {
    var pg = shape(call(input, 'GET', 'pages/' + idOf(p.page)));
    var blocks = call(input, 'GET', 'blocks/' + idOf(p.page) + '/children?page_size=100');
    pg.text = (blocks.results || []).map(blockText).filter(function (t) { return t !== ''; }).join('\n');
    return pg;
  }
  // search
  var found = call(input, 'POST', 'search', { query: p.query || '', page_size: Math.max(1, Math.min(Number(p.limit) || 20, 100)) });
  return (found.results || []).map(function (r) {
    var title = '';
    if (r.object === 'database') title = plainText(r.title);
    else Object.keys(r.properties || {}).forEach(function (k) { if (r.properties[k].type === 'title') title = plainText(r.properties[k].title); });
    return { id: r.id, kind: r.object, title: title, url: r.url };
  });
}
