// One script for every step of the module (input.step says which).
var API = 'https://gitlab.com/api/v4/';

function clean(o) {
  var out = {};
  Object.keys(o || {}).forEach(function (k) { if (o[k] !== undefined && o[k] !== null && o[k] !== '') out[k] = o[k]; });
  return out;
}
function call(input, method, path, body, query) {
  var req = { method: method, url: API + path, headers: { 'PRIVATE-TOKEN': input.credential.token } };
  if (query) req.query = clean(query);
  if (body) req.body = clean(body);
  var r = http.request(req);
  if (r.status >= 400) {
    var why = r.body && (r.body.message || r.body.error);
    throw new Error('GitLab answered ' + r.status + ': ' + (typeof why === 'string' ? why : JSON.stringify(why || r.body).slice(0, 300)));
  }
  return r.body;
}
// Pages of a list until there are enough items.
function list(input, path, query, limit) {
  var want = Math.max(1, Math.min(Number(limit) || 20, 1000)), out = [];
  for (var page = 1; out.length < want; page++) {
    var size = Math.max(20, Math.min(100, want - out.length));
    query.per_page = String(size);
    query.page = String(page);
    var got = call(input, 'GET', path, null, query);
    if (!Array.isArray(got)) break;
    out = out.concat(got);
    if (got.length < size) break;
  }
  return out.slice(0, want);
}
// The project of a path (group/project), an address or an id, ready for the address of a request.
function project(v) {
  var s = String(v || '').trim();
  if (/^https?:\/\//i.test(s)) s = s.replace(/^https?:\/\/[^\/]+\//i, '').split(/[?#]/)[0].replace(/\/-\/.*$/, '');
  s = s.replace(/\.git$/, '').replace(/^\/+|\/+$/g, '');
  if (!s) throw new Error('Say which project: its path (group/project), address or id.');
  return 'projects/' + encodeURIComponent(s);
}
function issueNumber(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/(?:issues|work_items)\/(\d+)/) || s.match(/^#?(\d+)$/);
  if (!m) throw new Error('Say which issue: its number or address.');
  return m[1];
}
function name(u) { return u ? (u.username || u.name || '') : ''; }
function issue(i) {
  return { number: i.iid, id: i.id, title: i.title || '', description: i.description || '', state: i.state || '', labels: i.labels || [],
    author: name(i.author), assignees: (i.assignees || []).map(name), url: i.web_url || '',
    createdAt: i.created_at || '', updatedAt: i.updated_at || '', closedAt: i.closed_at || '' };
}
function brief(i) { return { number: i.iid, id: i.id, title: i.title || '', state: i.state || '', url: i.web_url || '' }; }
function pipeline(p) {
  return { id: p.id, status: p.status || '', ref: p.ref || '', sha: p.sha || '', source: p.source || '', url: p.web_url || '',
    createdAt: p.created_at || '', updatedAt: p.updated_at || '' };
}

function execute(input) {
  var p = input.params, base = project(p.project);
  switch (input.step) {
    case 'listIssues':
      return list(input, base + '/issues', { state: p.state || 'opened', labels: p.labels, search: p.search }, p.limit).map(issue);
    case 'createIssue':
      return brief(call(input, 'POST', base + '/issues', { title: p.title, description: p.description, labels: p.labels, due_date: p.due }));
    case 'commentIssue': {
      var n = issueNumber(p.issue);
      var note = call(input, 'POST', base + '/issues/' + n + '/notes', { body: p.text });
      return { id: note.id, issue: Number(n), createdAt: note.created_at || '' };
    }
    case 'closeIssue':
      return brief(call(input, 'PUT', base + '/issues/' + issueNumber(p.issue), { state_event: 'close' }));
    case 'listMergeRequests':
      return list(input, base + '/merge_requests', { state: p.state || 'opened' }, p.limit).map(function (m) {
        return { number: m.iid, id: m.id, title: m.title || '', state: m.state || '', draft: !!m.draft, sourceBranch: m.source_branch || '',
          targetBranch: m.target_branch || '', author: name(m.author), url: m.web_url || '',
          createdAt: m.created_at || '', updatedAt: m.updated_at || '', mergedAt: m.merged_at || '' };
      });
    case 'listPipelines':
      return list(input, base + '/pipelines', { ref: p.ref, status: p.status }, p.limit).map(pipeline);
    case 'startPipeline': {
      var vars = p.variables;
      if (typeof vars === 'string' && vars.trim()) vars = JSON.parse(vars);
      var body = { ref: p.ref || 'main' };
      if (vars && typeof vars === 'object' && Object.keys(vars).length) {
        body.variables = Object.keys(vars).map(function (k) { return { key: k, value: String(vars[k]) }; });
      }
      return pipeline(call(input, 'POST', base + '/pipeline', body));
    }
    case 'setCommitStatus': {
      var sha = String(p.sha || '').trim();
      var st = call(input, 'POST', base + '/statuses/' + encodeURIComponent(sha),
        { state: p.state || 'success', name: p.name, description: p.description, target_url: p.link });
      return { id: st.id, sha: st.sha || sha, state: st.status || p.state || '', name: st.name || p.name || '', link: st.target_url || '' };
    }
  }
  throw new Error('unknown step ' + input.step);
}
