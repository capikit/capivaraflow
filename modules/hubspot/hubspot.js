// One script for every step of the module (input.step says which).
var API = 'https://api.hubapi.com/crm/v3/objects/';
var CONTACT = ['email', 'firstname', 'lastname', 'phone', 'company', 'lifecyclestage'];
var DEAL = ['dealname', 'amount', 'dealstage', 'pipeline', 'closedate', 'deal_currency_code', 'hubspot_owner_id'];

function call(input, method, path, body, query) {
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.token } };
  if (body) req.body = body;
  if (query) req.query = query;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('HubSpot answered ' + r.status + ': ' + ((r.body && r.body.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body || {};
}
function num(v) { return v === null || v === undefined || v === '' ? null : Number(v); }
function contact(c) {
  var p = c.properties || {};
  return {
    id: c.id, email: p.email || '', firstName: p.firstname || '', lastName: p.lastname || '', phone: p.phone || '', company: p.company || '',
    stage: p.lifecyclestage || '', createdAt: c.createdAt || p.createdate || null, changedAt: c.updatedAt || p.lastmodifieddate || null
  };
}
function deal(d) {
  var p = d.properties || {};
  return {
    id: d.id, name: p.dealname || '', amount: num(p.amount), currency: p.deal_currency_code || '', stage: p.dealstage || '', pipeline: p.pipeline || '',
    closeDate: p.closedate || null, owner: p.hubspot_owner_id || '', createdAt: d.createdAt || p.createdate || null, changedAt: d.updatedAt || p.hs_lastmodifieddate || null
  };
}
// The settings of a contact as HubSpot's properties; empty ones are left out.
function contactProps(p) {
  var more = p.more;
  if (typeof more === 'string' && more.trim()) more = JSON.parse(more);
  var out = {};
  if (more && typeof more === 'object' && !Array.isArray(more)) Object.keys(more).forEach(function (k) { out[k] = more[k]; });
  var own = { email: p.email, firstname: p.firstName, lastname: p.lastName, phone: p.phone, company: p.company };
  Object.keys(own).forEach(function (k) { if (own[k] !== '' && own[k] !== null && own[k] !== undefined) out[k] = own[k]; });
  return out;
}
function link(id, type) { return { to: { id: String(id).trim() }, types: [{ associationCategory: 'HUBSPOT_DEFINED', associationTypeId: type }] }; }
function limit(v, def) { return Math.max(1, Math.min(Number(v) || def, 100)); }

function execute(input) {
  var p = input.params;
  if (input.step === 'findContact') {
    var words = String(p.query || '').trim(), search = { properties: CONTACT, limit: limit(p.limit, 10) };
    if (/^\S+@\S+\.\S+$/.test(words)) search.filterGroups = [{ filters: [{ propertyName: 'email', operator: 'EQ', value: words.toLowerCase() }] }];
    else search.query = words;
    return (call(input, 'POST', 'contacts/search', search).results || []).map(contact);
  }
  if (input.step === 'createContact') {
    var fresh = contactProps(p);
    if (!Object.keys(fresh).length) throw new Error('give at least one field of the contact');
    return contact(call(input, 'POST', 'contacts', { properties: fresh }));
  }
  if (input.step === 'updateContact') {
    var who = String(p.contact || '').trim(), byEmail = who.indexOf('@') > 0;
    var changes = contactProps(p);
    if (!Object.keys(changes).length) throw new Error('give at least one field to change');
    return contact(call(input, 'PATCH', 'contacts/' + encodeURIComponent(who), { properties: changes }, byEmail ? { idProperty: 'email' } : null));
  }
  if (input.step === 'listDeals') {
    var q = { properties: DEAL, limit: limit(p.limit, 25), sorts: [{ propertyName: 'createdate', direction: 'DESCENDING' }] };
    if (p.stage) q.filterGroups = [{ filters: [{ propertyName: 'dealstage', operator: 'EQ', value: String(p.stage) }] }];
    return (call(input, 'POST', 'deals/search', q).results || []).map(deal);
  }
  if (input.step === 'createDeal') {
    var props = { dealname: p.name, dealstage: p.stage || 'appointmentscheduled', pipeline: p.pipeline || 'default' };
    if (p.amount !== '' && p.amount !== null && p.amount !== undefined && !isNaN(Number(p.amount))) props.amount = String(Number(p.amount));
    if (p.closeDate) {
      var t = Date.parse(p.closeDate);
      if (isNaN(t)) throw new Error('the closing date is not a date: ' + p.closeDate);
      props.closedate = new Date(t).toISOString();
    }
    var body = { properties: props };
    if (p.contact) body.associations = [link(p.contact, 3)]; // deal to contact
    return deal(call(input, 'POST', 'deals', body));
  }
  // addNote
  var to = [];
  if (p.contact) to.push(link(p.contact, 202)); // note to contact
  if (p.deal) to.push(link(p.deal, 214)); // note to deal
  if (!to.length) throw new Error('give the contact or the deal the note is about');
  // The note's text is HTML: the line breaks of plain text are kept.
  var html = String(p.text || '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/\r?\n/g, '<br>');
  var note = call(input, 'POST', 'notes', { properties: { hs_note_body: html, hs_timestamp: new Date().toISOString() }, associations: to });
  return { id: note.id, createdAt: note.createdAt || null };
}
