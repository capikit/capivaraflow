// One script for every step of the module (input.step says which).
var API = 'https://tasks.googleapis.com/tasks/v1';

function call(input, method, path, opt) {
  opt = opt || {};
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (opt.query) req.query = opt.query;
  if (opt.body) req.body = opt.body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Google Tasks answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body && typeof r.body === 'object' ? r.body : {};
}
function shape(t, list) {
  return {
    id: t.id, list: list, title: t.title || '', notes: t.notes || '', done: t.status === 'completed', due: String(t.due || '').slice(0, 10),
    completedAt: t.completed || '', changedAt: t.updated || '', parent: t.parent || '', url: t.webViewLink || ''
  };
}
// The service keeps the day of a due date, written as a moment at midnight.
function dueOf(v) {
  var s = String(v).trim(), m = s.match(/^\d{4}-\d{2}-\d{2}/);
  if (!m) {
    var d = new Date(s);
    if (isNaN(d.getTime())) throw new Error('the due date is not a date: ' + s);
    m = [d.toISOString().slice(0, 10)];
  }
  return m[0] + 'T00:00:00.000Z';
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listLists') {
    return (call(input, 'GET', '/users/@me/lists', { query: { maxResults: '100' } }).items || []).map(function (l) {
      return { id: l.id, name: l.title, changedAt: l.updated || '' };
    });
  }
  // @default is the service's name for the main list of the account.
  var list = String(p.list || '').trim() || '@default';
  var tasks = '/lists/' + (list === '@default' ? list : encodeURIComponent(list)) + '/tasks';
  if (input.step === 'listTasks') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 2000)), out = [], token = '';
    for (var pages = 0; out.length < want && pages < 20; pages++) {
      // Tasks ticked in the service's own apps are hidden as well as completed.
      var q = { maxResults: String(Math.min(want, 100)), showCompleted: p.done ? 'true' : 'false', showHidden: p.done ? 'true' : 'false' };
      if (token) q.pageToken = token;
      var page = call(input, 'GET', tasks, { query: q });
      (page.items || []).forEach(function (t) { if (out.length < want) out.push(shape(t, list)); });
      token = page.nextPageToken;
      if (!token) break;
    }
    return out;
  }
  if (input.step === 'createTask') {
    var body = { title: String(p.title || '') };
    if (p.notes) body.notes = String(p.notes);
    if (p.due) body.due = dueOf(p.due);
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
