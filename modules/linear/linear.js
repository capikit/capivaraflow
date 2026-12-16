// One script for every step of the module (input.step says which).
// Linear answers 200 with an "errors" list when a query fails: that is an error here.
function gql(input, query, variables) {
  var r = http.request({ method: 'POST', url: 'https://api.linear.app/graphql', headers: { Authorization: input.credential.key },
    body: { query: query, variables: variables || {} } });
  var b = r.body || {};
  if (b.errors && b.errors.length) {
    throw new Error('Linear refused: ' + b.errors.map(function (e) { return (e.extensions && e.extensions.userPresentableMessage) || e.message; }).join('; '));
  }
  if (r.status >= 400) throw new Error('Linear answered ' + r.status + ': ' + JSON.stringify(b).slice(0, 300));
  return b.data || {};
}
var ISSUE = 'id identifier title description url priority priorityLabel dueDate createdAt updatedAt state { name } assignee { name } team { key }';
function shape(i) {
  return { id: i.id || '', key: i.identifier || '', title: i.title || '', description: i.description || '', state: (i.state || {}).name || '',
    priority: i.priority || 0, priorityName: i.priorityLabel || '', assignee: (i.assignee || {}).name || '', team: (i.team || {}).key || '',
    due: i.dueDate || '', url: i.url || '', createdAt: i.createdAt || '', updatedAt: i.updatedAt || '' };
}
function brief(i) { return { id: i.id || '', key: i.identifier || '', title: i.title || '', state: (i.state || {}).name || '', url: i.url || '' }; }
// The identifier (ENG-12) out of an address, or the value as given.
function issueRef(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/issue\/([A-Za-z0-9]+-\d+)/);
  if (m) return m[1].toUpperCase();
  if (!s || /[\/\s]/.test(s)) throw new Error('Say which issue: its identifier (ENG-12), address or id.');
  return s;
}
function stateId(states, name, where) {
  var want = String(name || '').trim().toLowerCase();
  var found = (states || []).filter(function (s) { return String(s.name).toLowerCase() === want; })[0];
  if (!found) throw new Error(where + ' has no state "' + name + '". Its states: ' + (states || []).map(function (s) { return s.name; }).join(', '));
  return found.id;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listIssues') {
    var want = Math.max(1, Math.min(Number(p.limit) || 50, 1000)), out = [], after = null, filter = {};
    if (p.team) filter.team = { key: { eqIgnoreCase: String(p.team).trim() } };
    if (p.state) filter.state = { name: { eqIgnoreCase: String(p.state).trim() } };
    if (p.words) filter.or = [{ title: { containsIgnoreCase: p.words } }, { description: { containsIgnoreCase: p.words } }];
    while (out.length < want) {
      var page = (gql(input, 'query($filter: IssueFilter, $first: Int, $after: String) { issues(filter: $filter, first: $first, after: $after, orderBy: updatedAt) { nodes { ' + ISSUE + ' } pageInfo { hasNextPage endCursor } } }',
        { filter: filter, first: Math.min(100, want - out.length), after: after }).issues) || {};
      (page.nodes || []).forEach(function (i) { out.push(shape(i)); });
      if (!page.pageInfo || !page.pageInfo.hasNextPage || !(page.nodes || []).length) break;
      after = page.pageInfo.endCursor;
    }
    return out;
  }
  if (input.step === 'createIssue') {
    var t = String(p.team || '').trim();
    var byId = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(t);
    var teams = (gql(input, 'query($filter: TeamFilter) { teams(filter: $filter, first: 1) { nodes { id key states { nodes { id name } } } } }',
      { filter: byId ? { id: { eq: t } } : { key: { eqIgnoreCase: t } } }).teams || {}).nodes || [];
    if (!teams.length) throw new Error('No team "' + t + '" is visible to this API key.');
    var data = { teamId: teams[0].id, title: p.title };
    if (p.description) data.description = p.description;
    if (Number(p.priority) > 0) data.priority = Number(p.priority);
    if (p.state) data.stateId = stateId((teams[0].states || {}).nodes, p.state, 'The team ' + teams[0].key);
    var made = gql(input, 'mutation($input: IssueCreateInput!) { issueCreate(input: $input) { success issue { id identifier title url state { name } } } }', { input: data }).issueCreate || {};
    return brief(made.issue || {});
  }
  var ref = issueRef(p.issue);
  if (input.step === 'setState') {
    var cur = gql(input, 'query($id: String!) { issue(id: $id) { id identifier team { key states { nodes { id name } } } } }', { id: ref }).issue;
    if (!cur) throw new Error('No issue ' + ref + ' is visible to this API key.');
    var sid = stateId(((cur.team || {}).states || {}).nodes, p.state, 'The team ' + ((cur.team || {}).key || 'of ' + ref));
    var done = gql(input, 'mutation($id: String!, $input: IssueUpdateInput!) { issueUpdate(id: $id, input: $input) { success issue { id identifier title url state { name } } } }',
      { id: cur.id, input: { stateId: sid } }).issueUpdate || {};
    return brief(done.issue || {});
  }
  // comment
  var target = gql(input, 'query($id: String!) { issue(id: $id) { id identifier } }', { id: ref }).issue;
  if (!target) throw new Error('No issue ' + ref + ' is visible to this API key.');
  var c = (gql(input, 'mutation($input: CommentCreateInput!) { commentCreate(input: $input) { success comment { id url createdAt } } }',
    { input: { issueId: target.id, body: p.text } }).commentCreate || {}).comment || {};
  return { id: c.id || '', issue: target.identifier || ref, url: c.url || '', createdAt: c.createdAt || '' };
}
