// One script for every step of the module (input.step says which).
var API = 'https://api.calendly.com/';

function call(input, path, query) {
  var req = { method: 'GET', url: API + path, headers: { Authorization: 'Bearer ' + input.credential.token } };
  if (query) req.query = query;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Calendly answered ' + r.status + ': ' + ((r.body && (r.body.message || r.body.title)) || JSON.stringify(r.body).slice(0, 300)));
  return r.body || {};
}
// Calendly names things by an address; its last part is the id.
function tail(uri) { return String(uri || '').split(/[?#]/)[0].replace(/\/+$/, '').split('/').pop(); }
// The owner of the token: lists are asked for by the address of a person.
function me(input) {
  var uri = (call(input, 'users/me').resource || {}).uri;
  if (!uri) throw new Error('Calendly did not say who owns this token.');
  return uri;
}
// Pages of a list until there are enough rows.
function pages(input, path, query, limit) {
  var want = Math.max(1, Math.min(Number(limit) || 50, 1000)), out = [];
  while (out.length < want) {
    query.count = String(Math.min(100, want - out.length));
    var res = call(input, path, query);
    out = out.concat(res.collection || []);
    var next = (res.pagination || {}).next_page_token;
    if (!next || !(res.collection || []).length) break;
    query.page_token = next;
  }
  return out.slice(0, want);
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listEvents') {
    var q = { user: me(input), sort: 'start_time:asc' };
    if (p.status && p.status !== 'all') q.status = p.status;
    if (p.from) q.min_start_time = String(p.from);
    if (p.to) q.max_start_time = String(p.to);
    if (p.email) q.invitee_email = String(p.email).trim();
    return pages(input, 'scheduled_events', q, p.limit).map(function (e) {
      var loc = e.location || {};
      return { id: tail(e.uri), name: e.name || '', status: e.status || '', start: e.start_time || '', end: e.end_time || '',
        location: loc.join_url || loc.location || loc.type || '', guests: (e.invitees_counter || {}).active || 0,
        eventType: tail(e.event_type), createdAt: e.created_at || '' };
    });
  }
  if (input.step === 'listInvitees') {
    var id = tail(String(p.event || '').trim().replace(/\/invitees.*$/, ''));
    if (!/^[A-Za-z0-9-]+$/.test(id)) throw new Error('Say which meeting: its id or address.');
    return pages(input, 'scheduled_events/' + id + '/invitees', {}, p.limit).map(function (i) {
      var answers = {};
      (i.questions_and_answers || []).forEach(function (a) { answers[a.question] = a.answer; });
      return { id: tail(i.uri), name: i.name || '', email: i.email || '', status: i.status || '', timezone: i.timezone || '', answers: answers,
        cancelUrl: i.cancel_url || '', rescheduleUrl: i.reschedule_url || '', createdAt: i.created_at || '' };
    });
  }
  // listEventTypes
  var query = { user: me(input) };
  if (p.activeOnly !== false) query.active = 'true';
  return pages(input, 'event_types', query, 200).map(function (t) {
    return { id: tail(t.uri), name: t.name || '', slug: t.slug || '', minutes: t.duration || 0, kind: t.kind || '', active: !!t.active, url: t.scheduling_url || '' };
  });
}
