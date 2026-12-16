// One script for every step of the module (input.step says which).
var API = 'https://people.googleapis.com/v1/';
var FIELDS = 'names,emailAddresses,phoneNumbers,organizations,biographies';

function call(input, method, path, opt) {
  opt = opt || {};
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (opt.query) req.query = opt.query;
  if (opt.body) req.body = opt.body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Google Contacts answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body && typeof r.body === 'object' ? r.body : {};
}
// people/c123 out of an id, a bare c123 or the address of the contact's page.
function idOf(v) {
  var s = String(v || '').trim(), m = s.match(/\/person\/(\w+)/);
  if (m) return 'people/' + m[1];
  return s.indexOf('people/') === 0 ? s : 'people/' + s;
}
function values(list) { return (list || []).map(function (e) { return e.value || ''; }).filter(Boolean); }
function shape(c) {
  var n = (c.names || [])[0] || {}, o = (c.organizations || [])[0] || {}, emails = values(c.emailAddresses), phones = values(c.phoneNumbers);
  return {
    id: c.resourceName, name: n.displayName || '', firstName: n.givenName || '', lastName: n.familyName || '',
    email: emails[0] || '', emails: emails, phone: phones[0] || '', phones: phones,
    company: o.name || '', jobTitle: o.title || '', notes: ((c.biographies || [])[0] || {}).value || ''
  };
}
function given(v) { return v !== undefined && v !== null && String(v).trim() !== ''; }
// The first entry of a list takes the new value; the others stay.
function first(list, value) {
  var out = (list || []).slice(), old = out[0] || {};
  out[0] = old.type ? { value: String(value), type: old.type } : { value: String(value) };
  return out;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'find') {
    // The service asks for a search with no words first, so that it has the contacts at hand.
    call(input, 'GET', 'people:searchContacts', { query: { query: '', readMask: 'names' } });
    var found = call(input, 'GET', 'people:searchContacts',
      { query: { query: String(p.query || ''), readMask: FIELDS, pageSize: String(Math.max(1, Math.min(Number(p.limit) || 10, 30))) } });
    return (found.results || []).map(function (r) { return shape(r.person || {}); });
  }
  if (input.step === 'list') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 2000)), out = [], token = '';
    for (var pages = 0; out.length < want && pages < 20; pages++) {
      var q = { personFields: FIELDS, pageSize: String(Math.min(want, 1000)), sortOrder: p.order || 'LAST_MODIFIED_DESCENDING' };
      if (token) q.pageToken = token;
      var page = call(input, 'GET', 'people/me/connections', { query: q });
      (page.connections || []).forEach(function (c) { if (out.length < want) out.push(shape(c)); });
      token = page.nextPageToken;
      if (!token) break;
    }
    return out;
  }
  if (input.step === 'create') {
    var body = {};
    if (given(p.firstName) || given(p.lastName)) body.names = [{ givenName: String(p.firstName || ''), familyName: String(p.lastName || '') }];
    if (given(p.email)) body.emailAddresses = [{ value: String(p.email) }];
    if (given(p.phone)) body.phoneNumbers = [{ value: String(p.phone) }];
    if (given(p.company) || given(p.jobTitle)) body.organizations = [{ name: String(p.company || ''), title: String(p.jobTitle || '') }];
    if (given(p.notes)) body.biographies = [{ value: String(p.notes), contentType: 'TEXT_PLAIN' }];
    if (!Object.keys(body).length) throw new Error('give at least a name, an e-mail or a phone');
    return shape(call(input, 'POST', 'people:createContact', { query: { personFields: FIELDS }, body: body }));
  }
  var id = idOf(p.contact);
  if (input.step === 'update') {
    // A change must carry the version of the contact it was made on.
    var now = call(input, 'GET', id, { query: { personFields: FIELDS + ',metadata' } });
    var patch = { resourceName: now.resourceName || id, etag: now.etag, metadata: now.metadata }, mask = [];
    if (given(p.firstName) || given(p.lastName)) {
      var n = (now.names || [])[0] || {};
      var name = { givenName: given(p.firstName) ? String(p.firstName) : n.givenName || '', familyName: given(p.lastName) ? String(p.lastName) : n.familyName || '' };
      ['middleName', 'honorificPrefix', 'honorificSuffix'].forEach(function (k) { if (n[k]) name[k] = n[k]; });
      patch.names = [name];
      mask.push('names');
    }
    if (given(p.email)) { patch.emailAddresses = first(now.emailAddresses, p.email); mask.push('emailAddresses'); }
    if (given(p.phone)) { patch.phoneNumbers = first(now.phoneNumbers, p.phone); mask.push('phoneNumbers'); }
    if (given(p.company) || given(p.jobTitle)) {
      var orgs = (now.organizations || []).slice(), o = orgs[0] || {};
      orgs[0] = { name: given(p.company) ? String(p.company) : o.name || '', title: given(p.jobTitle) ? String(p.jobTitle) : o.title || '' };
      patch.organizations = orgs;
      mask.push('organizations');
    }
    if (given(p.notes)) { patch.biographies = [{ value: String(p.notes), contentType: 'TEXT_PLAIN' }]; mask.push('biographies'); }
    if (!mask.length) return shape(now);
    return shape(call(input, 'PATCH', id + ':updateContact', { query: { updatePersonFields: mask.join(','), personFields: FIELDS }, body: patch }));
  }
  // delete
  call(input, 'DELETE', id + ':deleteContact');
  return { id: id, deleted: true };
}
