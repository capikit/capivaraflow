// One script for every step of the module (input.step says which).
var API = 'https://graph.microsoft.com/v1.0/me/todo/lists';

function call(input, method, url, opt) {
  opt = opt || {};
  var req = { method: method, url: url.indexOf('https://') === 0 ? url : API + url, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (opt.query) req.query = opt.query;
  if (opt.body) req.body = opt.body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('To Do answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body && typeof r.body === 'object' ? r.body : {};
}
// The id of a list from its name; empty is the list new tasks go to. Ids
// are long and have no spaces, so one of those is used as it is.
function listId(input, v) {
  v = String(v || '').trim();
  if (v.length >= 40 && !/\s/.test(v)) return v;
  var lists = call(input, 'GET', '', { query: { $top: '100' } }).value || [];
  for (var i = 0; i < lists.length; i++) {
    var l = lists[i];
    if (v === '' ? l.wellknownListName === 'defaultList' : String(l.displayName).toLowerCase() === v.toLowerCase()) return l.id;
  }
  if (v === '') throw new Error('the account has no main list; say which list');
  throw new Error('there is no list named ' + v + ' (the lists: ' + lists.map(function (l) { return l.displayName; }).join(', ') + ')');
}
function day(d) { return d && d.dateTime ? String(d.dateTime).slice(0, 10) : ''; }
function stamp(d) { return d && d.dateTime ? String(d.dateTime).replace(/\.\d+$/, '') + (d.timeZone === 'UTC' ? 'Z' : '') : ''; }
function shape(t, list) {
  return {
    id: t.id, list: list, title: t.title || '', notes: (t.body || {}).content || '', done: t.status === 'completed', important: t.importance === 'high',
    due: day(t.dueDateTime), createdAt: t.createdDateTime || '', changedAt: t.lastModifiedDateTime || '', completedAt: stamp(t.completedDateTime)
  };
}
// A due date has no time of day: only its date part is kept.
function dueOf(v) {
  var s = String(v).trim(), m = s.match(/^\d{4}-\d{2}-\d{2}/);
  if (!m) {
    var d = new Date(s);
    if (isNaN(d.getTime())) throw new Error('the due date is not a date: ' + s);
    m = [d.toISOString().slice(0, 10)];
  }
  return { dateTime: m[0] + 'T00:00:00', timeZone: 'UTC' };
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listLists') {
    return (call(input, 'GET', '', { query: { $top: '100' } }).value || []).map(function (l) {
      return { id: l.id, name: l.displayName, main: l.wellknownListName === 'defaultList', shared: !!l.isShared };
    });
  }
  var list = listId(input, p.list), tasks = '/' + encodeURIComponent(list) + '/tasks';
  if (input.step === 'listTasks') {
    var want = Math.max(1, Math.min(Number(p.limit) || 50, 1000)), out = [], next = tasks;
    var q = { $top: String(Math.min(want, 100)) };
    if (p.open) q.$filter = "status ne 'completed'";
    for (var pages = 0; next && out.length < want && pages < 20; pages++) {
      var page = call(input, 'GET', next, q ? { query: q } : {});
      (page.value || []).forEach(function (t) { if (out.length < want) out.push(shape(t, list)); });
      next = page['@odata.nextLink'];
      q = null; // the address of the next page already carries it
    }
    return out;
  }
  if (input.step === 'createTask') {
    var body = { title: String(p.title || '') };
    if (p.notes) body.body = { content: String(p.notes), contentType: 'text' };
    if (p.due) body.dueDateTime = dueOf(p.due);
    if (p.important) body.importance = 'high';
    return shape(call(input, 'POST', tasks, { body: body }), list);
  }
  var one = tasks + '/' + encodeURIComponent(String(p.task || '').trim());
  if (input.step === 'completeTask') {
    var done = call(input, 'PATCH', one, { body: { status: 'completed' } });
    if (!done.id) done.id = String(p.task);
    return shape(done, list);
  }
  // deleteTask
  call(input, 'DELETE', one);
  return { id: String(p.task), list: list, deleted: true };
}
