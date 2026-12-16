// One script for every step of the module (input.step says which).
// Everything goes through the GraphQL Admin API.
var VERSION = '2026-10';

function shopOf(input) {
  var s = String(input.credential.shop || '').trim().toLowerCase().replace(/^https?:\/\//, '').split('/')[0].replace(/\.myshopify\.com$/, '');
  if (!/^[a-z0-9][a-z0-9-]*$/.test(s)) throw new Error('the store of the connection must be the name before .myshopify.com');
  return s;
}
// The token of an app made in the store's admin, or one asked with the
// client ID and secret of an app of the Dev Dashboard (valid for a day).
function tokenOf(input) {
  var c = input.credential;
  if (c.token) return c.token;
  if (!c.clientId || !c.clientSecret) throw new Error('the connection needs an access token, or a client ID and secret');
  var r = http.request({
    method: 'POST', url: 'https://' + shopOf(input) + '.myshopify.com/admin/oauth/access_token',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: $h.form({ grant_type: 'client_credentials', client_id: c.clientId, client_secret: c.clientSecret })
  });
  if (r.status >= 400 || !r.body || !r.body.access_token) throw new Error('Shopify did not give a token (' + r.status + '): ' + JSON.stringify(r.body).slice(0, 300));
  return r.body.access_token;
}
function gql(input, token, query, variables) {
  var r = http.request({
    method: 'POST', url: 'https://' + shopOf(input) + '.myshopify.com/admin/api/' + VERSION + '/graphql.json',
    headers: { 'X-Shopify-Access-Token': token }, body: { query: query, variables: variables || {} }
  });
  var b = r.body || {};
  if (r.status >= 400) throw new Error('Shopify answered ' + r.status + ': ' + JSON.stringify(b.errors || b).slice(0, 300));
  if (b.errors && b.errors.length) throw new Error('Shopify: ' + b.errors.map(function (e) { return e.message; }).join('; '));
  return b.data || {};
}
// Stops on the errors a change reports about its values.
function checked(result) {
  var errs = (result && result.userErrors) || [];
  if (errs.length) throw new Error('Shopify: ' + errs.map(function (e) { return (e.field ? e.field.join('.') + ': ' : '') + e.message; }).join('; '));
  return result || {};
}
// gid://shopify/Order/123 from 123 (or as given), and back.
function gid(kind, v) {
  var s = String(v || '').trim();
  return /^\d+$/.test(s) ? 'gid://shopify/' + kind + '/' + s : s;
}
function short(id) { return id ? String(id).split('/').pop().split('?')[0] : ''; }
function num(v) { return v === null || v === undefined || v === '' ? null : Number(v); }
function limit(v, def) { return Math.max(1, Math.min(Number(v) || def, 250)); }
function quoted(s) { return '"' + String(s).replace(/["\\]/g, '') + '"'; }

var ORDER = 'id name createdAt cancelledAt email displayFinancialStatus displayFulfillmentStatus statusPageUrl ' +
  'totalPriceSet { shopMoney { amount currencyCode } } customer { id displayName }';
var ORDER_FULL = ORDER + ' phone note tags lineItems(first: 100) { nodes { title quantity sku originalUnitPriceSet { shopMoney { amount } } } } ' +
  'shippingAddress { name address1 address2 city province zip country phone }';

function order(o) {
  var money = (o.totalPriceSet || {}).shopMoney || {};
  return {
    id: short(o.id), number: o.name, createdAt: o.createdAt || null, total: num(money.amount), currency: money.currencyCode || '',
    payment: String(o.displayFinancialStatus || '').toLowerCase(), fulfillment: String(o.displayFulfillmentStatus || '').toLowerCase(),
    email: o.email || '', customerId: short((o.customer || {}).id), customerName: (o.customer || {}).displayName || '',
    cancelled: !!o.cancelledAt, url: o.statusPageUrl || ''
  };
}
function fullOrder(o) {
  var out = order(o), a = o.shippingAddress;
  out.note = o.note || '';
  out.tags = o.tags || [];
  out.phone = o.phone || '';
  out.products = ((o.lineItems || {}).nodes || []).map(function (l) {
    return { title: l.title, quantity: l.quantity, sku: l.sku || '', price: num(((l.originalUnitPriceSet || {}).shopMoney || {}).amount) };
  });
  out.shipTo = a ? {
    name: a.name || '', address: [a.address1, a.address2].filter(function (x) { return x; }).join(', '), city: a.city || '',
    region: a.province || '', zip: a.zip || '', country: a.country || '', phone: a.phone || ''
  } : null;
  return out;
}

function execute(input) {
  var p = input.params, token = tokenOf(input);
  if (input.step === 'listOrders') {
    var terms = [];
    if (p.status && p.status !== 'any') terms.push('status:' + p.status);
    if (p.payment && p.payment !== 'any') terms.push('financial_status:' + p.payment);
    if (p.since) {
      var t = Date.parse(p.since);
      if (isNaN(t)) throw new Error('since is not a date: ' + p.since);
      terms.push('created_at:>=' + quoted(new Date(t).toISOString()));
    }
    if (p.search) terms.push(String(p.search));
    var listed = gql(input, token, 'query($n: Int!, $q: String) { orders(first: $n, query: $q, sortKey: CREATED_AT, reverse: true) { nodes { ' + ORDER + ' } } }',
      { n: limit(p.limit, 25), q: terms.join(' ') });
    return ((listed.orders || {}).nodes || []).map(order);
  }
  if (input.step === 'getOrder') {
    var ref = String(p.order || '').trim();
    if (/^\d+$/.test(ref) || ref.indexOf('gid://') === 0) {
      var byId = gql(input, token, 'query($id: ID!) { order(id: $id) { ' + ORDER_FULL + ' } }', { id: gid('Order', ref) }).order;
      // A short number may be the one people see (1001) and not an id.
      if (byId || ref.indexOf('gid://') === 0 || ref.length > 9) {
        if (!byId) throw new Error('there is no order ' + ref);
        return fullOrder(byId);
      }
    }
    var name = ref.charAt(0) === '#' || !/^\d+$/.test(ref) ? ref : '#' + ref;
    var byName = gql(input, token, 'query($q: String) { orders(first: 1, query: $q) { nodes { ' + ORDER_FULL + ' } } }', { q: 'name:' + quoted(name) });
    var hit = ((byName.orders || {}).nodes || [])[0];
    if (!hit) throw new Error('there is no order ' + ref);
    return fullOrder(hit);
  }
  if (input.step === 'listProducts') {
    var prods = gql(input, token, 'query($n: Int!, $q: String) { shop { currencyCode } products(first: $n, query: $q) { nodes { id title handle status vendor productType tags ' +
      'totalInventory createdAt variants(first: 1) { nodes { id sku price } } } } }', { n: limit(p.limit, 25), q: String(p.search || '') });
    var currency = (prods.shop || {}).currencyCode || '';
    return ((prods.products || {}).nodes || []).map(function (x) {
      var v = ((x.variants || {}).nodes || [])[0] || {};
      return {
        id: short(x.id), title: x.title, handle: x.handle, status: String(x.status || '').toLowerCase(), vendor: x.vendor || '', kind: x.productType || '',
        tags: x.tags || [], stock: num(x.totalInventory), price: num(v.price), currency: currency, sku: v.sku || '', variantId: short(v.id), createdAt: x.createdAt || null
      };
    });
  }
  if (input.step === 'createProduct') {
    var product = { title: p.title, status: p.status === 'ACTIVE' ? 'ACTIVE' : 'DRAFT' };
    if (p.description) product.descriptionHtml = String(p.description);
    if (p.vendor) product.vendor = p.vendor;
    if (p.kind) product.productType = p.kind;
    var tags = String(p.tags || '').split(',').map(function (x) { return x.trim(); }).filter(function (x) { return x; });
    if (tags.length) product.tags = tags;
    var made = checked(gql(input, token, 'mutation($product: ProductCreateInput!) { productCreate(product: $product) { product { id title handle status ' +
      'variants(first: 1) { nodes { id price sku } } } userErrors { field message } } }', { product: product }).productCreate).product || {};
    var first = ((made.variants || {}).nodes || [])[0] || {};
    var hasPrice = p.price !== '' && p.price !== null && p.price !== undefined && !isNaN(Number(p.price));
    if (first.id && (hasPrice || p.sku)) {
      // The product is born with one variant: the price and the SKU are written on it.
      var change = { id: first.id };
      if (hasPrice) change.price = String(Number(p.price));
      if (p.sku) change.inventoryItem = { sku: String(p.sku) };
      var done = checked(gql(input, token, 'mutation($id: ID!, $variants: [ProductVariantsBulkInput!]!) { productVariantsBulkUpdate(productId: $id, variants: $variants) { ' +
        'productVariants { id price sku } userErrors { field message } } }', { id: made.id, variants: [change] }).productVariantsBulkUpdate);
      first = (done.productVariants || [])[0] || first;
    }
    return { id: short(made.id), title: made.title, handle: made.handle, status: String(made.status || '').toLowerCase(), variantId: short(first.id), price: num(first.price), sku: first.sku || '' };
  }
  if (input.step === 'setStock') {
    if (!p.sku && !p.variant) throw new Error('give the SKU or the id of the variant');
    var V = '{ id sku inventoryItem { id } }', found, variant;
    if (p.variant) {
      found = gql(input, token, 'query($id: ID!) { productVariant(id: $id) ' + V + ' locations(first: 1) { nodes { id } } }', { id: gid('ProductVariant', p.variant) });
      variant = found.productVariant;
    } else {
      found = gql(input, token, 'query($q: String) { productVariants(first: 1, query: $q) { nodes ' + V + ' } locations(first: 1) { nodes { id } } }', { q: 'sku:' + quoted(p.sku) });
      variant = ((found.productVariants || {}).nodes || [])[0];
    }
    if (!variant) throw new Error('there is no variant ' + (p.variant || p.sku));
    var location = p.location ? gid('Location', p.location) : (((found.locations || {}).nodes || [])[0] || {}).id;
    if (!location) throw new Error('the store has no location to keep stock at');
    var item = (variant.inventoryItem || {}).id, quantity = Math.round(Number(p.quantity) || 0);
    // changeFromQuantity: null writes the number whatever the stock was.
    var set = checked(gql(input, token, 'mutation($input: InventorySetQuantitiesInput!, $key: String!) { inventorySetQuantities(input: $input) @idempotent(key: $key) { ' +
      'inventoryAdjustmentGroup { changes { name delta } } userErrors { field message } } }',
      { key: $h.uuid(), input: { name: 'available', reason: 'correction', quantities: [{ inventoryItemId: item, locationId: location, quantity: quantity, changeFromQuantity: null }] } }).inventorySetQuantities);
    var delta = 0;
    ((set.inventoryAdjustmentGroup || {}).changes || []).forEach(function (c) { if (c.name === 'available') delta = c.delta; });
    return { variantId: short(variant.id), sku: variant.sku || '', inventoryItemId: short(item), locationId: short(location), quantity: quantity, change: delta };
  }
  // findCustomer
  var words = String(p.query || '').trim(), q = words;
  if (/^\S+@\S+$/.test(words)) q = 'email:' + quoted(words);
  else if (/^\+?[\d\s().-]{7,}$/.test(words)) q = 'phone:' + words.replace(/[^\d+]/g, '');
  var people = gql(input, token, 'query($n: Int!, $q: String) { customers(first: $n, query: $q) { nodes { id displayName firstName lastName ' +
    'defaultEmailAddress { emailAddress } defaultPhoneNumber { phoneNumber } numberOfOrders amountSpent { amount currencyCode } tags createdAt } } }', { n: limit(p.limit, 10), q: q });
  return ((people.customers || {}).nodes || []).map(function (c) {
    return {
      id: short(c.id), name: c.displayName || '', firstName: c.firstName || '', lastName: c.lastName || '',
      email: (c.defaultEmailAddress || {}).emailAddress || '', phone: (c.defaultPhoneNumber || {}).phoneNumber || '',
      orders: num(c.numberOfOrders) || 0, spent: num((c.amountSpent || {}).amount), currency: (c.amountSpent || {}).currencyCode || '',
      tags: c.tags || [], createdAt: c.createdAt || null
    };
  });
}
