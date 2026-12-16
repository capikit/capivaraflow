// One script for every step of the module (input.step says which).

// The account's name out of "acme", "acme.zendesk.com" or an address.
function hostOf(input) {
  var s = String(input.credential.subdomain || '').trim().replace(/^https?:\/\//i, '').split('/')[0].replace(/\.zendesk\.com$/i, '');
  if (!/^[a-z0-9][a-z0-9-]*$/i.test(s)) throw new Error('The connection needs the subdomain: the name before .zendesk.com.');
  return s.toLowerCase() + '.zendesk.com';
}
// Zendesk takes "e-mail/token" and the API token as HTTP Basic: they go in the
// address and the request carries them as the Authorization header.
function call(input, method, path, body, query) {
  var c = input.credential;
  var req = { method: method, url: 'https://' + encodeURIComponent(String(c.email).trim() + '/token') + ':' + encodeURIComponent(c.token) + '@' + hostOf(input) + '/api/v2/' + path,
    headers: { Accept: 'application/json' } };
  if (query) req.query = query;
  if (body) req.body = body;
  var r = http.request(req);
  if (r.status >= 400) {
    var b = r.body || {};
    throw new Error('Zendesk answered ' + r.status + ': ' + (b.description || (typeof b.error === 'string' ? b.error : '') || JSON.stringify(b).slice(0, 300)) +
      (b.details ? ' ' + JSON.stringify(b.details).slice(0, 200) : ''));
  }
  return r.body || {};
}
function ticketId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/tickets\/(\d+)/) || s.match(/^#?(\d+)$/);
  if (!m) throw new Error('Say which ticket: its number or address.');
  return m[1];
}
function url(input, id) { return id ? 'https://' + hostOf(input) + '/agent/tickets/' + id : ''; }
function shape(input, t) {
  return { id: t.id, subject: t.subject || '', description: t.description || '', status: t.status || '', priority: t.priority || '', type: t.type || '',
    tags: t.tags || [], requester: t.requester_id || null, assignee: t.assignee_id || null, url: url(input, t.id),
    createdAt: t.created_at || '', updatedAt: t.updated_at || '' };
}
function brief(input, t) { return { id: t.id, subject: t.subject || '', status: t.status || '', url: url(input, t.id) }; }

function execute(input) {
  var p = input.params;
  if (input.step === 'search') {
    var want = Math.max(1, Math.min(Number(p.limit) || 50, 1000)), out = [];
    for (var page = 1; out.length < want; page++) {
      var res = call(input, 'GET', 'search.json', null, { query: ('type:ticket ' + String(p.query || '')).trim(), sort_by: 'updated_at', sort_order: 'desc',
        per_page: String(Math.min(100, want)), page: String(page) });
      (res.results || []).forEach(function (t) { out.push(shape(input, t)); });
      if (!res.next_page || !(res.results || []).length) break;
    }
    return out.slice(0, want);
  }
  if (input.step === 'getTicket') return shape(input, call(input, 'GET', 'tickets/' + ticketId(p.ticket) + '.json').ticket || {});
  if (input.step === 'createTicket') {
    var t = { subject: p.subject, comment: { body: p.text } };
    if (p.requesterEmail) {
      t.requester = { email: String(p.requesterEmail).trim() };
      t.requester.name = p.requesterName || t.requester.email;
    }
    if (p.priority && p.priority !== 'none') t.priority = p.priority;
    var tags = String(p.tags || '').split(',').map(function (g) { return g.trim(); }).filter(function (g) { return g; });
    if (tags.length) t.tags = tags;
    return brief(input, call(input, 'POST', 'tickets.json', { ticket: t }).ticket || {});
  }
  var id = ticketId(p.ticket);
  var change = input.step === 'comment' ? { comment: { body: p.text, public: p.public !== false } } : { status: p.status || 'solved' };
  var done = call(input, 'PUT', 'tickets/' + id + '.json', { ticket: change }).ticket || {};
  if (done.id === undefined) done.id = Number(id);
  return brief(input, done);
}
