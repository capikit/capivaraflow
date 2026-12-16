// One script for every step of the module (input.step says which).
var API = 'https://api.stripe.com/v1/';
// Currencies whose amounts have no decimals, or three; every other has two.
var ZERO = ['bif', 'clp', 'djf', 'gnf', 'jpy', 'kmf', 'krw', 'mga', 'pyg', 'rwf', 'ugx', 'vnd', 'vuv', 'xaf', 'xof', 'xpf'];
var THREE = ['bhd', 'jod', 'kwd', 'omr', 'tnd'];

function factor(currency) {
  var c = String(currency || '').toLowerCase();
  return ZERO.indexOf(c) >= 0 ? 1 : THREE.indexOf(c) >= 0 ? 1000 : 100;
}
// An amount of the API (smallest unit) in the main unit of its currency, and back.
function major(amount, currency) { return typeof amount === 'number' ? amount / factor(currency) : null; }
function minor(amount, currency) {
  var n = Math.round(Number(amount) * factor(currency));
  // Stripe wants three-decimal amounts rounded to the nearest ten.
  return factor(currency) === 1000 ? Math.round(n / 10) * 10 : n;
}
function iso(seconds) { return seconds ? new Date(seconds * 1000).toISOString() : null; }

function call(input, method, path, values) {
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.secretKey } };
  if (method === 'GET') req.query = values || {};
  else {
    req.headers['Content-Type'] = 'application/x-www-form-urlencoded';
    req.body = $h.form(values || {});
  }
  var r = http.request(req);
  if (r.status >= 400) {
    var e = (r.body && r.body.error) || {};
    throw new Error('Stripe answered ' + r.status + ': ' + (e.message || JSON.stringify(r.body).slice(0, 300)));
  }
  return r.body || {};
}
function customer(c) {
  return { id: c.id, name: c.name || '', email: c.email || '', phone: c.phone || '', description: c.description || '', createdAt: iso(c.created) };
}
function charge(c) {
  var bill = c.billing_details || {};
  return {
    id: c.id, amount: major(c.amount, c.currency), currency: String(c.currency || '').toUpperCase(), status: c.status, paid: !!c.paid,
    refunded: !!c.refunded, amountRefunded: major(c.amount_refunded || 0, c.currency), description: c.description || '',
    customer: (c.customer && c.customer.id) || c.customer || '', email: bill.email || c.receipt_email || '',
    paymentIntent: (c.payment_intent && c.payment_intent.id) || c.payment_intent || '', receiptUrl: c.receipt_url || '', createdAt: iso(c.created)
  };
}
function limit(v, def) { return Math.max(1, Math.min(Number(v) || def, 100)); }
function isIntent(id) { return id.indexOf('pi_') === 0; }

function execute(input) {
  var p = input.params;
  if (input.step === 'findCustomer') {
    var found = call(input, 'GET', 'customers', { email: String(p.email || '').trim(), limit: limit(p.limit, 10) });
    return (found.data || []).map(customer);
  }
  if (input.step === 'createCustomer') {
    return customer(call(input, 'POST', 'customers', { name: p.name, email: p.email, phone: p.phone, description: p.description }));
  }
  if (input.step === 'createPaymentLink') {
    var price = String(p.price || '').trim();
    if (!price) {
      if (!p.product || !(Number(p.amount) > 0)) throw new Error('give a price id, or a product name and an amount');
      var currency = String(p.currency || 'usd').toLowerCase();
      price = call(input, 'POST', 'prices', { currency: currency, unit_amount: minor(p.amount, currency), 'product_data[name]': p.product }).id;
    }
    var link = { 'line_items[0][price]': price, 'line_items[0][quantity]': Math.max(1, Math.round(Number(p.quantity) || 1)) };
    if (p.redirect) {
      link['after_completion[type]'] = 'redirect';
      link['after_completion[redirect][url]'] = p.redirect;
    }
    var made = call(input, 'POST', 'payment_links', link);
    return { id: made.id, url: made.url, active: !!made.active };
  }
  if (input.step === 'listPayments') {
    var q = { limit: limit(p.limit, 20), customer: p.customer };
    if (p.since) {
      var t = Date.parse(p.since);
      if (isNaN(t)) throw new Error('since is not a date: ' + p.since);
      q['created[gte]'] = Math.floor(t / 1000);
    }
    return (call(input, 'GET', 'charges', q).data || []).map(charge);
  }
  var id = String(p.id || '').trim();
  if (input.step === 'getPayment') {
    if (!isIntent(id)) return charge(call(input, 'GET', 'charges/' + encodeURIComponent(id)));
    var pi = call(input, 'GET', 'payment_intents/' + encodeURIComponent(id), { 'expand[]': 'latest_charge' });
    if (pi.latest_charge && typeof pi.latest_charge === 'object') return charge(pi.latest_charge);
    // Not charged yet: what the payment itself says.
    return {
      id: pi.id, amount: major(pi.amount, pi.currency), currency: String(pi.currency || '').toUpperCase(), status: pi.status, paid: false, refunded: false,
      amountRefunded: 0, description: pi.description || '', customer: pi.customer || '', email: pi.receipt_email || '', paymentIntent: pi.id, receiptUrl: '', createdAt: iso(pi.created)
    };
  }
  // refund
  var body = {};
  body[isIntent(id) ? 'payment_intent' : 'charge'] = id;
  if (p.reason && p.reason !== 'none') body.reason = p.reason;
  if (Number(p.amount) > 0) {
    // The amount is given in the main unit: the payment says which currency it is in.
    var paid = call(input, 'GET', (isIntent(id) ? 'payment_intents/' : 'charges/') + encodeURIComponent(id));
    body.amount = minor(p.amount, paid.currency);
  }
  var r = call(input, 'POST', 'refunds', body);
  return {
    id: r.id, amount: major(r.amount, r.currency), currency: String(r.currency || '').toUpperCase(), status: r.status,
    charge: r.charge || '', paymentIntent: r.payment_intent || '', createdAt: iso(r.created)
  };
}
