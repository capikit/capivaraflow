// One script for every step of the module (input.step says which).
// Requests are signed with AWS Signature Version 4.

// Percent-encoding as the signature wants it: everything but letters, digits, - _ . ~
function enc(s) {
  return encodeURIComponent(String(s)).replace(/[!'()*]/g, function (c) { return '%' + c.charCodeAt(0).toString(16).toUpperCase(); });
}
function encPath(key) { return String(key).split('/').map(enc).join('/'); }

// The signing time as 20130524T000000Z. A connection never holds signingTime: tests set it to get a fixed signature.
function stamp(cred) {
  return cred.signingTime || new Date().toISOString().replace(/[-:]/g, '').replace(/\.\d+/, '');
}
function canonicalQuery(pairs) {
  return pairs.map(function (p) { return [enc(p[0]), enc(p[1])]; })
    .sort(function (a, b) { return a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : a[1] < b[1] ? -1 : a[1] > b[1] ? 1 : 0; })
    .map(function (p) { return p[0] + '=' + p[1]; }).join('&');
}
// The signature of a request: headers is {lowercase name: value}, hash the SHA-256 of the body (hex) or UNSIGNED-PAYLOAD.
function sign(cred, region, when, method, path, query, headers, hash) {
  var names = Object.keys(headers).sort();
  var request = [method, path, canonicalQuery(query),
    names.map(function (n) { return n + ':' + String(headers[n]).trim().replace(/\s+/g, ' ') + '\n'; }).join(''),
    names.join(';'), hash].join('\n');
  var day = when.slice(0, 8), scope = day + '/' + region + '/s3/aws4_request';
  var text = ['AWS4-HMAC-SHA256', when, scope, $h.sha256(request)].join('\n');
  var key = $h.hmacSha256('AWS4' + cred.secretKey, day, false);
  ['' + region, 's3', 'aws4_request'].forEach(function (part) { key = $h.hmacSha256(key, part, true); });
  return { signature: $h.hmacSha256(key, text, true), scope: scope, signed: names.join(';') };
}

// Where a bucket answers: its own host name, or a path under the region's host when its name has a dot
// (the certificate does not cover those).
function place(cred, bucket, key) {
  var region = String(cred.region || 'us-east-1').trim();
  var base = 's3' + (region === 'us-east-1' ? '' : '.' + region) + '.amazonaws.com';
  bucket = String(bucket || '').trim();
  if (!bucket) throw new Error('give the bucket');
  var dotted = bucket.indexOf('.') >= 0;
  return {
    region: region, host: dotted ? base : bucket + '.' + base,
    path: (dotted ? '/' + enc(bucket) : '') + '/' + encPath(String(key || '').replace(/^\/+/, ''))
  };
}

function unxml(s) {
  return String(s).replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&amp;/g, '&');
}
function tag(xml, name) {
  var m = String(xml).match(new RegExp('<' + name + '>([\\s\\S]*?)</' + name + '>'));
  return m ? unxml(m[1]) : '';
}
function asText(body) { return typeof body === 'string' ? body : (body === null || body === undefined ? '' : JSON.stringify(body)); }

// A signed request. query is a list of [name, value]; body is text.
function call(input, method, at, query, body, type) {
  var cred = input.credential, when = stamp(cred);
  var hash = $h.sha256(body || '');
  var headers = { host: at.host, 'x-amz-content-sha256': hash, 'x-amz-date': when };
  var s = sign(cred, at.region, when, method, at.path, query, headers, hash);
  var send = {
    Authorization: 'AWS4-HMAC-SHA256 Credential=' + cred.accessKey + '/' + s.scope + ', SignedHeaders=' + s.signed + ', Signature=' + s.signature,
    'x-amz-content-sha256': hash, 'x-amz-date': when
  };
  if (type) send['Content-Type'] = type;
  var q = canonicalQuery(query);
  var req = { method: method, url: 'https://' + at.host + at.path + (q ? '?' + q : ''), headers: send };
  if (method === 'PUT') req.body = body || '';
  var r = http.request(req);
  if (r.status >= 400) {
    var xml = asText(r.body);
    throw new Error('Amazon S3 answered ' + r.status + (tag(xml, 'Code') ? ': ' + tag(xml, 'Code') + ' (' + tag(xml, 'Message') + ')' : ''));
  }
  return r;
}

function execute(input) {
  var p = input.params, cred = input.credential;
  if (input.step === 'list') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 5000)), out = [], token = '';
    while (out.length < want) {
      var q = [['list-type', '2'], ['max-keys', String(Math.min(1000, want - out.length))]];
      if (p.prefix) q.push(['prefix', p.prefix]);
      if (token) q.push(['continuation-token', token]);
      var xml = asText(call(input, 'GET', place(cred, p.bucket, ''), q).body);
      (xml.match(/<Contents>[\s\S]*?<\/Contents>/g) || []).forEach(function (c) {
        out.push({ key: tag(c, 'Key'), size: Number(tag(c, 'Size') || 0), changedAt: tag(c, 'LastModified'), etag: tag(c, 'ETag').replace(/"/g, '') });
      });
      token = tag(xml, 'NextContinuationToken');
      if (tag(xml, 'IsTruncated') !== 'true' || !token) break;
    }
    return out.slice(0, want);
  }
  if (!String(p.key || '').replace(/^\/+/, '')) throw new Error('give the key of the object');
  var key = String(p.key).replace(/^\/+/, ''), at = place(cred, p.bucket, key);
  if (input.step === 'read') {
    var r = call(input, 'GET', at, []);
    var text = asText(r.body);
    return { key: key, text: text, type: r.headers['content-type'] || '', changedAt: r.headers['last-modified'] ? new Date(r.headers['last-modified']).toISOString() : '' };
  }
  if (input.step === 'write') {
    var body = String(p.text === null || p.text === undefined ? '' : p.text);
    var w = call(input, 'PUT', at, [], body, (p.mime || 'text/plain') + '; charset=utf-8');
    return { bucket: String(p.bucket).trim(), key: key, etag: String(w.headers.etag || '').replace(/"/g, '') };
  }
  if (input.step === 'remove') {
    call(input, 'DELETE', at, []);
    return { bucket: String(p.bucket).trim(), key: key, deleted: true };
  }
  // link: the object is looked up first, so a link is never made for something that is not there.
  var head = call(input, 'HEAD', at, []);
  var seconds = Math.max(1, Math.min(Math.round((Number(p.minutes) || 60) * 60), 604800));
  var when = stamp(cred), day = when.slice(0, 8);
  var query = [['X-Amz-Algorithm', 'AWS4-HMAC-SHA256'], ['X-Amz-Credential', cred.accessKey + '/' + day + '/' + at.region + '/s3/aws4_request'],
    ['X-Amz-Date', when], ['X-Amz-Expires', String(seconds)], ['X-Amz-SignedHeaders', 'host']];
  var s = sign(cred, at.region, when, 'GET', at.path, query, { host: at.host }, 'UNSIGNED-PAYLOAD');
  var from = new Date(when.replace(/^(\d{4})(\d{2})(\d{2})T(\d{2})(\d{2})(\d{2})Z$/, '$1-$2-$3T$4:$5:$6Z'));
  return {
    key: key, url: 'https://' + at.host + at.path + '?' + canonicalQuery(query) + '&X-Amz-Signature=' + s.signature,
    expiresAt: new Date(from.getTime() + seconds * 1000).toISOString(),
    size: Number(head.headers['content-length'] || 0), type: head.headers['content-type'] || ''
  };
}
