// One script for every step of the module (input.step says which).

// The organization's slug out of "acme", "acme.sentry.io" or an address.
function org(input) {
  var s = String(input.credential.organization || '').trim();
  var m = s.match(/\/organizations\/([^\/?#]+)/) || s.match(/^(?:https?:\/\/)?([a-z0-9][a-z0-9_-]*)\.sentry\.io/i);
  if (m) s = m[1];
  if (!/^[a-z0-9][a-z0-9_-]*$/i.test(s)) throw new Error('The connection needs the organization: its slug, as in the address of Sentry.');
  return s.toLowerCase();
}
function call(input, method, path, body, query) {
  var req = { method: method, url: 'https://sentry.io/api/0/organizations/' + org(input) + '/' + path, headers: { Authorization: 'Bearer ' + input.credential.token } };
  if (query) req.query = query;
  if (body) req.body = body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Sentry answered ' + r.status + ': ' + ((r.body && typeof r.body.detail === 'string' && r.body.detail) || JSON.stringify(r.body).slice(0, 300)));
  return r.body;
}
function issueId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/issues\/(\d+)/) || s.match(/^(\d+)$/);
  if (!m) throw new Error('Say which issue: its id (the number in its address) or address.');
  return m[1];
}
function shape(i) {
  return { id: i.id || '', shortId: i.shortId || '', title: i.title || '', culprit: i.culprit || '', level: i.level || '', status: i.status || '',
    events: Number(i.count) || 0, users: Number(i.userCount) || 0, project: (i.project || {}).slug || '',
    firstSeen: i.firstSeen || '', lastSeen: i.lastSeen || '', url: i.permalink || '' };
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listIssues') {
    // The address is written by hand: an empty search must be sent as "query=" (without it Sentry lists only what is unresolved).
    var parts = ['query=' + encodeURIComponent(String(p.query === null || p.query === undefined ? '' : p.query)),
      'limit=' + Math.max(1, Math.min(Number(p.limit) || 25, 100)), 'sort=' + encodeURIComponent(p.sort || 'date')];
    if (p.period) parts.push('statsPeriod=' + encodeURIComponent(String(p.period).trim()));
    if (String(p.project || '').trim()) parts.push('project=' + encodeURIComponent(String(p.project).trim()));
    var got = call(input, 'GET', 'issues/?' + parts.join('&'));
    return (Array.isArray(got) ? got : []).map(shape);
  }
  var id = issueId(p.issue);
  if (input.step === 'getIssue') return shape(call(input, 'GET', 'issues/' + id + '/') || {});
  // resolveIssue
  var done = call(input, 'PUT', 'issues/' + id + '/', { status: 'resolved' }) || {};
  return { id: done.id || id, shortId: done.shortId || '', title: done.title || '', status: done.status || '', url: done.permalink || '' };
}
