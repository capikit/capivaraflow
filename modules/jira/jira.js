// One script for every step of the module (input.step says which).

// The site's name out of "acme", "acme.atlassian.net" or an address.
function siteOf(input) {
  var s = String(input.credential.site || '').trim().replace(/^https?:\/\//i, '').split('/')[0].replace(/\.atlassian\.net$/i, '');
  if (!/^[a-z0-9][a-z0-9-]*$/i.test(s)) throw new Error('The connection needs the site: the name before .atlassian.net.');
  return s.toLowerCase();
}
// Jira Cloud takes the e-mail and the API token as HTTP Basic: they go in the
// address and the request carries them as the Authorization header.
function call(input, method, path, body) {
  var c = input.credential;
  var req = { method: method, url: 'https://' + encodeURIComponent(c.email) + ':' + encodeURIComponent(c.token) + '@' + siteOf(input) + '.atlassian.net/rest/api/3/' + path,
    headers: { Accept: 'application/json' } };
  if (body) req.body = body;
  var r = http.request(req);
  if (r.status >= 400) {
    var b = r.body || {}, why = (b.errorMessages || []).concat(Object.keys(b.errors || {}).map(function (k) { return k + ': ' + b.errors[k]; })).join('; ');
    throw new Error('Jira answered ' + r.status + ': ' + (why || JSON.stringify(b).slice(0, 300)));
  }
  return r.body || {};
}
function keyOf(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/browse\/([A-Za-z][A-Za-z0-9_]*-\d+)/) || s.match(/[?&]selectedIssue=([A-Za-z][A-Za-z0-9_]*-\d+)/) || s.match(/\/issues\/([A-Za-z][A-Za-z0-9_]*-\d+)/);
  if (m) return m[1].toUpperCase();
  if (!s || /[\/\s]/.test(s)) throw new Error('Say which issue: its key (APP-12) or address.');
  return s;
}
// Plain text as a document in Atlassian's format: one paragraph per line.
function doc(text) {
  var lines = String(text || '').split(/\r?\n/).filter(function (l) { return l.trim() !== ''; });
  return { type: 'doc', version: 1, content: lines.map(function (l) { return { type: 'paragraph', content: [{ type: 'text', text: l }] }; }) };
}
// A document in Atlassian's format as plain text.
function plain(n) {
  if (!n) return '';
  if (typeof n === 'string') return n;
  if (n.type === 'text') return n.text || '';
  if (n.type === 'hardBreak') return '\n';
  if (n.type === 'mention' || n.type === 'emoji' || n.type === 'status' || n.type === 'date') return (n.attrs && (n.attrs.text || n.attrs.shortName || n.attrs.timestamp)) || '';
  if (n.type === 'inlineCard') return (n.attrs && n.attrs.url) || '';
  var inner = (n.content || []).map(plain).join('');
  return /^(paragraph|heading|codeBlock|rule)$/.test(n.type) ? inner + '\n' : inner;
}
var FIELDS = ['summary', 'status', 'issuetype', 'priority', 'assignee', 'reporter', 'labels', 'project', 'created', 'updated', 'duedate'];
function person(u) { return u ? (u.displayName || u.emailAddress || u.accountId || '') : ''; }
function shape(input, i, withText) {
  var f = i.fields || {};
  var out = { key: i.key || '', id: i.id || '', summary: f.summary || '' };
  if (withText) out.description = plain(f.description).replace(/\n{3,}/g, '\n\n').trim();
  out.status = (f.status || {}).name || '';
  out.type = (f.issuetype || {}).name || '';
  out.priority = (f.priority || {}).name || '';
  out.assignee = person(f.assignee);
  out.reporter = person(f.reporter);
  out.labels = f.labels || [];
  out.project = (f.project || {}).key || '';
  out.createdAt = f.created || '';
  out.updatedAt = f.updated || '';
  out.due = f.duedate || '';
  out.url = i.key ? 'https://' + siteOf(input) + '.atlassian.net/browse/' + i.key : '';
  return out;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'search') {
    var want = Math.max(1, Math.min(Number(p.limit) || 50, 1000)), out = [], token = null;
    while (out.length < want) {
      var q = { jql: String(p.jql || ''), maxResults: Math.min(100, want - out.length), fields: FIELDS };
      if (token) q.nextPageToken = token;
      var res = call(input, 'POST', 'search/jql', q);
      (res.issues || []).forEach(function (i) { out.push(shape(input, i, false)); });
      if (!res.nextPageToken || res.nextPageToken === token || !(res.issues || []).length) break;
      token = res.nextPageToken;
    }
    return out.slice(0, want);
  }
  if (input.step === 'getIssue') {
    return shape(input, call(input, 'GET', 'issue/' + encodeURIComponent(keyOf(p.issue)) + '?fields=' + FIELDS.concat('description').join(',')), true);
  }
  if (input.step === 'createIssue') {
    var fields = { project: { key: String(p.project || '').trim().toUpperCase() }, issuetype: { name: p.type || 'Task' }, summary: p.summary };
    if (String(p.description || '').trim()) fields.description = doc(p.description);
    var labels = String(p.labels || '').split(',').map(function (l) { return l.trim(); }).filter(function (l) { return l; });
    if (labels.length) fields.labels = labels;
    if (p.priority) fields.priority = { name: p.priority };
    if (p.assignee) fields.assignee = { accountId: p.assignee };
    var made = call(input, 'POST', 'issue', { fields: fields });
    return { key: made.key || '', id: made.id || '', url: made.key ? 'https://' + siteOf(input) + '.atlassian.net/browse/' + made.key : '' };
  }
  if (input.step === 'comment') {
    var key = keyOf(p.issue);
    var c = call(input, 'POST', 'issue/' + encodeURIComponent(key) + '/comment', { body: doc(p.text) });
    return { id: c.id || '', issue: key, createdAt: c.created || '' };
  }
  // move
  var k = keyOf(p.issue), wanted = String(p.status || '').trim().toLowerCase();
  var ways = call(input, 'GET', 'issue/' + encodeURIComponent(k) + '/transitions').transitions || [];
  var way = ways.filter(function (t) { return String((t.to || {}).name || '').toLowerCase() === wanted; })[0] ||
    ways.filter(function (t) { return String(t.name || '').toLowerCase() === wanted; })[0];
  if (!way) {
    throw new Error('From where it is, ' + k + ' cannot go to "' + p.status + '". It can go to: ' +
      (ways.map(function (t) { return (t.to || {}).name || t.name; }).join(', ') || 'nowhere'));
  }
  call(input, 'POST', 'issue/' + encodeURIComponent(k) + '/transitions', { transition: { id: way.id } });
  return { key: k, status: (way.to || {}).name || way.name, url: 'https://' + siteOf(input) + '.atlassian.net/browse/' + k };
}
