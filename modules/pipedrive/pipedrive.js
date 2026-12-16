// One script for every step of the module (input.step says which).
function base(input) {
  var d = String(input.credential.domain || '').trim().toLowerCase().replace(/^https?:\/\//, '').split('/')[0].replace(/\.pipedrive\.com$/, '');
  if (!/^[a-z0-9][a-z0-9-]*$/.test(d)) throw new Error('the company domain of the connection must be the name before .pipedrive.com');
  return 'https://' + d + '.pipedrive.com/api/';
}
function call(input, method, path, body, query) {
  var req = { method: method, url: base(input) + path, headers: { 'x-api-token': input.credential.token } };
  if (body) req.body = body;
  if (query) req.query = query;
  var r = http.request(req);
  var b = r.body || {};
  if (r.status >= 400 || b.success === false) throw new Error('Pipedrive answered ' + r.status + ': ' + (b.error || JSON.stringify(b).slice(0, 300)));
  return b;
}
// A numeric id from a setting; empty stays out.
function id(v, name) {
  if (v === '' || v === null || v === undefined) return undefined;
  var n = Number(String(v).trim());
  if (!(n > 0) || Math.floor(n) !== n) throw new Error(name + ' must be a numeric id, got ' + v);
  return n;
}
function filled(v) { return v !== '' && v !== null && v !== undefined; }
function day(v, name) {
  var t = Date.parse(v);
  if (isNaN(t)) throw new Error(name + ' is not a date: ' + v);
  return new Date(t).toISOString().slice(0, 10);
}
function values(list) {
  return (list || []).map(function (x) { return typeof x === 'string' ? x : (x && x.value) || ''; }).filter(function (x) { return x; });
}
function primary(list) {
  var hit = '';
  (list || []).forEach(function (x) { if (x && x.primary && x.value) hit = x.value; });
  return hit || values(list)[0] || '';
}
function person(x) {
  return {
    id: x.id, name: x.name || '', email: primary(x.emails), phone: primary(x.phones), emails: values(x.emails), phones: values(x.phones),
    organizationId: x.org_id || null, ownerId: x.owner_id || null, createdAt: x.add_time || null
  };
}
function deal(d) {
  return {
    id: d.id, title: d.title || '', value: typeof d.value === 'number' ? d.value : (filled(d.value) ? Number(d.value) : null), currency: d.currency || '',
    status: d.status || '', stageId: d.stage_id || null, pipelineId: d.pipeline_id || null, personId: d.person_id || null, organizationId: d.org_id || null,
    ownerId: d.owner_id || null, expectedCloseDate: d.expected_close_date || null, createdAt: d.add_time || null, changedAt: d.update_time || null
  };
}

function execute(input) {
  var p = input.params;
  if (input.step === 'findPerson') {
    var term = String(p.query || '').trim();
    var q = { term: term, limit: Math.max(1, Math.min(Number(p.limit) || 10, 100)) };
    if (/^\S+@\S+\.\S+$/.test(term)) {
      q.fields = 'email';
      q.exact_match = 'true';
    }
    var items = (call(input, 'GET', 'v2/persons/search', null, q).data || {}).items || [];
    return items.map(function (hit) {
      var x = hit.item || {}, org = x.organization || {};
      return {
        id: x.id, name: x.name || '', email: x.primary_email || values(x.emails)[0] || '', phone: values(x.phones)[0] || '', emails: values(x.emails), phones: values(x.phones),
        organizationId: org.id || null, organization: org.name || '', ownerId: (x.owner || {}).id || null
      };
    });
  }
  if (input.step === 'createPerson') {
    var who = { name: p.name };
    if (p.email) who.emails = [{ value: String(p.email).trim(), primary: true, label: 'work' }];
    if (p.phone) who.phones = [{ value: String(p.phone).trim(), primary: true, label: 'work' }];
    if (filled(p.organization)) who.org_id = id(p.organization, 'organization');
    return person(call(input, 'POST', 'v2/persons', who).data || {});
  }
  if (input.step === 'listDeals') {
    var dq = { sort_by: 'add_time', sort_direction: 'desc', limit: Math.max(1, Math.min(Number(p.limit) || 50, 500)) };
    if (p.status && p.status !== 'any') dq.status = p.status;
    if (filled(p.stage)) dq.stage_id = id(p.stage, 'stage');
    if (filled(p.person)) dq.person_id = id(p.person, 'person');
    return (call(input, 'GET', 'v2/deals', null, dq).data || []).map(deal);
  }
  if (input.step === 'createDeal') {
    var fresh = { title: p.title };
    if (filled(p.value) && !isNaN(Number(p.value))) fresh.value = Number(p.value);
    if (p.currency) fresh.currency = String(p.currency).toUpperCase();
    if (filled(p.person)) fresh.person_id = id(p.person, 'person');
    if (filled(p.organization)) fresh.org_id = id(p.organization, 'organization');
    if (filled(p.stage)) fresh.stage_id = id(p.stage, 'stage');
    if (p.closeDate) fresh.expected_close_date = day(p.closeDate, 'the closing date');
    return deal(call(input, 'POST', 'v2/deals', fresh).data || {});
  }
  if (input.step === 'updateDeal') {
    var change = {};
    if (filled(p.stage)) change.stage_id = id(p.stage, 'stage');
    if (p.status && p.status !== 'keep') change.status = p.status;
    if (p.status === 'lost' && p.lostReason) change.lost_reason = p.lostReason;
    if (p.title) change.title = p.title;
    if (filled(p.value) && !isNaN(Number(p.value))) change.value = Number(p.value);
    if (!Object.keys(change).length) throw new Error('give at least one thing to change');
    return deal(call(input, 'PATCH', 'v2/deals/' + id(p.deal, 'deal'), change).data || {});
  }
  if (input.step === 'addNote') {
    // The note's text is HTML: the line breaks of plain text are kept.
    var note = { content: String(p.text || '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/\r?\n/g, '<br>') };
    if (filled(p.deal)) note.deal_id = id(p.deal, 'deal');
    if (filled(p.person)) note.person_id = id(p.person, 'person');
    if (!note.deal_id && !note.person_id) throw new Error('give the deal or the person the note is about');
    var n = call(input, 'POST', 'v1/notes', note).data || {};
    return { id: n.id, dealId: n.deal_id || null, personId: n.person_id || null, createdAt: n.add_time || null };
  }
  // addActivity
  var act = { subject: p.subject, type: p.kind || 'call', due_date: p.date ? day(p.date, 'the day') : new Date().toISOString().slice(0, 10), done: !!p.done };
  if (p.time) {
    var m = String(p.time).trim().match(/^(\d{1,2}):(\d{2})/);
    if (!m) throw new Error('the time must be hours and minutes (14:30), got ' + p.time);
    act.due_time = (m[1].length < 2 ? '0' + m[1] : m[1]) + ':' + m[2];
  }
  if (filled(p.deal)) act.deal_id = id(p.deal, 'deal');
  if (filled(p.person)) act.participants = [{ person_id: id(p.person, 'person'), primary: true }];
  if (p.note) act.note = p.note;
  var a = call(input, 'POST', 'v2/activities', act).data || {};
  return { id: a.id, subject: a.subject || '', kind: a.type || '', date: a.due_date || null, time: a.due_time || '', done: !!a.done, dealId: a.deal_id || null, personId: a.person_id || null };
}
