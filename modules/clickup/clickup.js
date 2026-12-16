// One script for every step of the module (input.step says which).
var API = 'https://api.clickup.com/api/v2/';

function call(input, method, path, body, query) {
  var req = { method: method, url: API + path, headers: { Authorization: input.credential.token } };
  if (query) req.query = query;
  if (body) req.body = body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('ClickUp answered ' + r.status + ': ' + ((r.body && r.body.err) || JSON.stringify(r.body).slice(0, 300)));
  return r.body || {};
}
// The id of a list out of its address (.../li/123 or .../l/6-123-1), or as given.
function listId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/li\/(\d+)/) || s.match(/\/l\/\d+-(\d+)(?:-\d+)?/);
  if (m) return m[1];
  if (!/^\d+$/.test(s)) throw new Error('Say which list: its id or address.');
  return s;
}
// The id of a task out of its address (.../t/86abc), or as given.
function taskId(v) {
  var s = String(v || '').trim().replace(/^#/, '');
  var m = s.match(/\/t\/([A-Za-z0-9]+)(?:[\/?#]|$)/);
  if (m) return m[1];
  if (!/^[A-Za-z0-9]+$/.test(s)) throw new Error('Say which task: its id or address.');
  return s;
}
// ClickUp gives dates as milliseconds in a string.
function iso(ms) {
  var n = Number(ms);
  return ms === null || ms === undefined || ms === '' || isNaN(n) ? '' : new Date(n).toISOString();
}
function shape(t) {
  return { id: t.id || '', name: t.name || '', description: t.text_content || t.description || '', status: (t.status || {}).status || '',
    priority: (t.priority || {}).priority || '', assignees: (t.assignees || []).map(function (u) { return u.username || u.email || String(u.id); }),
    tags: (t.tags || []).map(function (g) { return g.name; }), due: iso(t.due_date), url: t.url || '',
    createdAt: iso(t.date_created), updatedAt: iso(t.date_updated) };
}
function brief(t) { return { id: t.id || '', name: t.name || '', status: (t.status || {}).status || '', url: t.url || '' }; }

function execute(input) {
  var p = input.params;
  if (input.step === 'listTasks') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 2000)), out = [], id = listId(p.list);
    for (var page = 0; out.length < want; page++) {
      var res = call(input, 'GET', 'list/' + id + '/task', null, { page: String(page), include_closed: p.closed ? 'true' : 'false' });
      (res.tasks || []).forEach(function (t) { out.push(shape(t)); });
      if (res.last_page !== false || !(res.tasks || []).length) break;
    }
    return out.slice(0, want);
  }
  if (input.step === 'createTask') {
    var body = { name: p.name };
    if (p.description) body.description = p.description;
    if (p.status) body.status = p.status;
    if (Number(p.priority) > 0) body.priority = Number(p.priority);
    if (p.due) {
      var when = Date.parse(p.due);
      if (isNaN(when)) throw new Error('The due date is not a date: ' + p.due);
      body.due_date = when;
      body.due_date_time = /\d[T ]\d/.test(String(p.due));
    }
    return brief(call(input, 'POST', 'list/' + listId(p.list) + '/task', body));
  }
  var task = taskId(p.task);
  if (input.step === 'setStatus') return brief(call(input, 'PUT', 'task/' + task, { status: p.status }));
  // comment
  var c = call(input, 'POST', 'task/' + task + '/comment', { comment_text: p.text, notify_all: !!p.notify });
  return { id: c.id === undefined ? '' : String(c.id), task: task, createdAt: iso(c.date) };
}
