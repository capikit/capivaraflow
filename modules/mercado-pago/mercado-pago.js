// One script for every step of the module (input.step says which).
var API = 'https://api.mercadopago.com/';

function call(input, method, path, body, query) {
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (query) req.query = query;
  if (method !== 'GET') {
    // Asked of every request that makes a payment or a refund, so a repeat does not charge twice.
    req.headers['X-Idempotency-Key'] = $h.uuid();
    req.body = body || {};
  }
  var r = http.request(req);
  if (r.status >= 400) {
    var b = r.body || {};
    var why = b.message || b.error || JSON.stringify(b).slice(0, 300);
    if (b.cause && b.cause[0] && b.cause[0].description) why += ' (' + b.cause[0].description + ')';
    throw new Error('Mercado Pago answered ' + r.status + ': ' + why);
  }
  return r.body || {};
}
function num(v) { return v === null || v === undefined || v === '' ? null : Number(v); }
function payment(p) {
  return {
    id: p.id, status: p.status, statusDetail: p.status_detail || '', amount: num(p.transaction_amount), currency: p.currency_id || '',
    description: p.description || '', reference: p.external_reference || '', method: p.payment_method_id || '', kind: p.payment_type_id || '',
    payerEmail: (p.payer && p.payer.email) || '', createdAt: p.date_created || null, approvedAt: p.date_approved || null
  };
}
// A date as the search wants it: with time and offset.
function stamp(v, name) {
  var t = Date.parse(v);
  if (isNaN(t)) throw new Error(name + ' is not a date: ' + v);
  return new Date(t).toISOString();
}

function execute(input) {
  var p = input.params;
  if (input.step === 'searchPayments') {
    var want = Math.max(1, Math.min(Number(p.limit) || 30, 100));
    var q = {
      sort: 'date_created', criteria: 'desc', range: 'date_created', limit: want,
      begin_date: p.since ? stamp(p.since, 'since') : 'NOW-30DAYS', end_date: p.until ? stamp(p.until, 'until') : 'NOW'
    };
    if (p.reference) q.external_reference = p.reference;
    var state = p.status && p.status !== 'any' ? p.status : '';
    if (state) q.status = state;
    var found = call(input, 'GET', 'v1/payments/search', null, q).results || [];
    return found.filter(function (x) { return !state || x.status === state; }).map(payment);
  }
  if (input.step === 'getPayment') {
    var one = call(input, 'GET', 'v1/payments/' + encodeURIComponent(String(p.id).trim()));
    var out = payment(one);
    out.refundedAmount = num(one.transaction_amount_refunded) || 0;
    out.netAmount = num((one.transaction_details || {}).net_received_amount);
    return out;
  }
  if (input.step === 'createLink') {
    var pref = { items: [{ title: p.title, quantity: Math.max(1, Math.round(Number(p.quantity) || 1)), unit_price: Number(p.amount), currency_id: String(p.currency || 'BRL').toUpperCase() }] };
    if (p.reference) pref.external_reference = String(p.reference);
    if (p.email) pref.payer = { email: p.email };
    if (p.redirect) {
      pref.back_urls = { success: p.redirect, pending: p.redirect, failure: p.redirect };
      pref.auto_return = 'approved';
    }
    if (p.notify) pref.notification_url = p.notify;
    var made = call(input, 'POST', 'checkout/preferences', pref);
    return { id: made.id, url: made.init_point, testUrl: made.sandbox_init_point || '', reference: made.external_reference || '' };
  }
  if (input.step === 'createPix') {
    var pix = { transaction_amount: Number(p.amount), payment_method_id: 'pix', payer: { email: p.email } };
    if (p.description) pix.description = p.description;
    if (p.reference) pix.external_reference = String(p.reference);
    if (p.notify) pix.notification_url = p.notify;
    if (Number(p.minutes) > 0) pix.date_of_expiration = new Date(Date.now() + Number(p.minutes) * 60000).toISOString().replace('Z', '+00:00');
    var charge = call(input, 'POST', 'v1/payments', pix);
    var data = (charge.point_of_interaction || {}).transaction_data || {};
    return {
      id: charge.id, status: charge.status, amount: num(charge.transaction_amount), currency: charge.currency_id || '',
      code: data.qr_code || '', url: data.ticket_url || '', expiresAt: charge.date_of_expiration || null, reference: charge.external_reference || ''
    };
  }
  // refund
  var r = call(input, 'POST', 'v1/payments/' + encodeURIComponent(String(p.id).trim()) + '/refunds', Number(p.amount) > 0 ? { amount: Number(p.amount) } : {});
  return { id: r.id, payment: r.payment_id, amount: num(r.amount), status: r.status, createdAt: r.date_created || null };
}
