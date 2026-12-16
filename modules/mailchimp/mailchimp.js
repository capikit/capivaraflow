// One script for every step of the module (input.step says which).
// The ending of the key (after the last dash) names the server of the account.
function base(input) {
  var key = String(input.credential.apiKey || '').trim();
  var dc = key.slice(key.lastIndexOf('-') + 1).toLowerCase();
  if (key.indexOf('-') < 0 || !/^[a-z]{2,4}\d{1,3}$/.test(dc)) throw new Error('the API key must end with its server, for example -us21');
  return 'https://' + dc + '.api.mailchimp.com/3.0/';
}
function call(input, method, path, body, query) {
  var req = { method: method, url: base(input) + path, headers: { Authorization: 'Bearer ' + String(input.credential.apiKey).trim() } };
  if (body) req.body = body;
  if (query) req.query = query;
  var r = http.request(req);
  var b = r.body && typeof r.body === 'object' ? r.body : {};
  if (r.status >= 400) throw new Error('Mailchimp answered ' + r.status + ': ' + (b.detail || b.title || JSON.stringify(r.body).slice(0, 300)));
  return b;
}
// A person is addressed by the MD5 of the lowercase e-mail.
function memberPath(p) {
  var email = String(p.email || '').trim().toLowerCase();
  if (email.indexOf('@') < 1) throw new Error('not an e-mail address: ' + p.email);
  return 'lists/' + encodeURIComponent(String(p.list).trim()) + '/members/' + $h.md5(email);
}
function names(v) {
  return (Array.isArray(v) ? v : String(v || '').split(',')).map(function (x) { return String(x).trim(); }).filter(function (x) { return x; });
}
function member(m) {
  var f = m.merge_fields || {};
  return {
    id: m.id, email: m.email_address || '', status: m.status || '', firstName: f.FNAME || '', lastName: f.LNAME || '', fields: f,
    tags: (m.tags || []).map(function (t) { return t.name; }), subscribedAt: m.timestamp_opt || m.timestamp_signup || null, changedAt: m.last_changed || null
  };
}
function setTags(input, p, add, remove) {
  var tags = add.map(function (n) { return { name: n, status: 'active' }; }).concat(remove.map(function (n) { return { name: n, status: 'inactive' }; }));
  if (tags.length) call(input, 'POST', memberPath(p) + '/tags', { tags: tags });
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listAudiences') {
    var lists = call(input, 'GET', 'lists', null, { count: Math.max(1, Math.min(Number(p.limit) || 50, 1000)) }).lists || [];
    return lists.map(function (l) {
      var s = l.stats || {};
      return { id: l.id, name: l.name, members: s.member_count || 0, unsubscribed: s.unsubscribe_count || 0, createdAt: l.date_created || null };
    });
  }
  if (input.step === 'listMembers') {
    var q = { count: Math.max(1, Math.min(Number(p.limit) || 100, 1000)) };
    if (p.status && p.status !== 'any') q.status = p.status;
    return (call(input, 'GET', 'lists/' + encodeURIComponent(String(p.list).trim()) + '/members', null, q).members || []).map(member);
  }
  if (input.step === 'getMember') return member(call(input, 'GET', memberPath(p)));
  if (input.step === 'upsertMember') {
    var fields = p.fields;
    if (typeof fields === 'string' && fields.trim()) fields = JSON.parse(fields);
    var merge = {};
    if (fields && typeof fields === 'object' && !Array.isArray(fields)) Object.keys(fields).forEach(function (k) { merge[k] = fields[k]; });
    if (p.firstName) merge.FNAME = p.firstName;
    if (p.lastName) merge.LNAME = p.lastName;
    var state = p.status || 'subscribed';
    var body = { email_address: String(p.email).trim(), status_if_new: state };
    if (p.force) body.status = state;
    if (Object.keys(merge).length) body.merge_fields = merge;
    var saved = member(call(input, 'PUT', memberPath(p), body));
    var tags = names(p.tags);
    if (tags.length) {
      setTags(input, p, tags, []);
      tags.forEach(function (t) { if (saved.tags.indexOf(t) < 0) saved.tags.push(t); });
    }
    return saved;
  }
  // tagMember
  var add = names(p.add), remove = names(p.remove);
  if (!add.length && !remove.length) throw new Error('give a tag to add or to remove');
  setTags(input, p, add, remove);
  return { email: String(p.email).trim().toLowerCase(), added: add, removed: remove };
}
