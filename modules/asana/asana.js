// One script for every step of the module (input.step says which).
var API = 'https://app.asana.com/api/1.0/';

function call(input, method, path, data, query) {
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.token, Accept: 'application/json' } };
  if (query) req.query = query;
  if (data) req.body = { data: data };
  var r = http.request(req);
  if (r.status >= 400) {
    var why = ((r.body && r.body.errors) || []).map(function (e) { return e.message; }).join('; ');
    throw new Error('Asana answered ' + r.status + ': ' + (why || JSON.stringify(r.body).slice(0, 300)));
  }
  return r.body || {};
}
// The id of a project out of its address (.../project/123/... or .../0/123/...), or as given.
function projectId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/project\/(\d+)/) || s.match(/\/0\/(\d+)/);
  if (m) return m[1];
  if (!/^\d+$/.test(s)) throw new Error('Say which project: its address or id.');
  return s;
}
// The id of a task out of its address (.../task/456 or .../0/123/456), or as given.
function taskId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/task\/(\d+)/) || s.match(/\/item\/(\d+)/) || s.match(/\/0\/\d+\/(\d+)/);
  if (m) return m[1];
  if (!/^\d+$/.test(s)) throw new Error('Say which task: its address or id.');
  return s;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listTasks') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 2000)), out = [], offset = '', pid = projectId(p.project);
    while (out.length < want) {
      var q = { limit: String(Math.min(100, want - out.length)),
        opt_fields: 'name,notes,completed,due_on,due_at,assignee.name,permalink_url,created_at,modified_at,memberships.project.gid,memberships.section.name' };
      if (!p.completed) q.completed_since = 'now';
      if (offset) q.offset = offset;
      var res = call(input, 'GET', 'projects/' + pid + '/tasks', null, q);
      (res.data || []).forEach(function (t) {
        var here = (t.memberships || []).filter(function (m) { return m.project && m.project.gid === pid; })[0] || (t.memberships || [])[0] || {};
        out.push({ id: t.gid || '', name: t.name || '', notes: t.notes || '', done: !!t.completed, due: t.due_at || t.due_on || '',
          assignee: (t.assignee || {}).name || '', section: (here.section || {}).name || '', url: t.permalink_url || '',
          createdAt: t.created_at || '', updatedAt: t.modified_at || '' });
      });
      offset = (res.next_page || {}).offset || '';
      if (!offset || !(res.data || []).length) break;
    }
    return out;
  }
  if (input.step === 'createTask') {
    var data = { name: p.name, projects: [projectId(p.project)] };
    if (p.notes) data.notes = p.notes;
    if (p.due) data[/\d[T ]\d/.test(String(p.due)) ? 'due_at' : 'due_on'] = String(p.due).trim();
    if (p.assignee) data.assignee = String(p.assignee).trim();
    var made = call(input, 'POST', 'tasks', data, { opt_fields: 'name,permalink_url' }).data || {};
    return { id: made.gid || '', name: made.name || '', url: made.permalink_url || '' };
  }
  var task = taskId(p.task);
  if (input.step === 'completeTask') {
    var t = call(input, 'PUT', 'tasks/' + task, { completed: true }, { opt_fields: 'name,completed,permalink_url' }).data || {};
    return { id: t.gid || task, name: t.name || '', done: !!t.completed, url: t.permalink_url || '' };
  }
  // comment
  var s = call(input, 'POST', 'tasks/' + task + '/stories', { text: p.text }).data || {};
  return { id: s.gid || '', task: task, createdAt: s.created_at || '' };
}
