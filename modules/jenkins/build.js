function execute(input) {
  var p = input.params, c = input.credential;
  var base = String(c.url).trim().replace(/\/+$/, '');
  var headers = { Authorization: 'Basic ' + $h.base64(String(c.username).trim() + ':' + String(c.apiToken).trim()) };
  // Jenkins answers with the address set in its own settings, which may not be
  // the one it is reached at from here: only the path is used.
  var here = function (address, from) {
    var i = String(address).indexOf(from);
    return i < 0 ? address : base + String(address).slice(i).replace(/\/+$/, '');
  };
  var read = function (address) {
    var res = http.request({ method: 'GET', url: address + '/api/json', headers: headers });
    // Just queued or being restarted: asked again until the time is over.
    if (res.status === 401 || res.status === 403) throw new Error('Jenkins answered HTTP ' + res.status);
    return res.status < 300 && res.body && typeof res.body === 'object' ? res.body : {};
  };

  var path = String(p.job).replace(/^\/+|\/+$/g, '').split('/')
    .map(function (s) { return '/job/' + encodeURIComponent(s); }).join('');
  var form = (p.parameters || []).filter(function (kv) { return kv && kv.name; }).map(function (kv) {
    return encodeURIComponent(kv.name) + '=' + encodeURIComponent(kv.value === null || kv.value === undefined ? '' : String(kv.value));
  });
  var res = http.request({
    method: 'POST',
    url: base + path + (form.length ? '/buildWithParameters' : '/build'),
    headers: { Authorization: headers.Authorization, 'Content-Type': 'application/x-www-form-urlencoded' },
    body: form.join('&')
  });
  if (res.status >= 300) throw new Error('Jenkins answered HTTP ' + res.status);
  var out = { job: p.job, queueUrl: res.headers.location || '' };
  if (!p.wait || !out.queueUrl) return out;

  var deadline = Date.now() + (p.timeout > 0 ? p.timeout : 30) * 60000;
  var queue = here(out.queueUrl, '/queue/');
  while (!out.buildUrl) {
    if (Date.now() > deadline) throw new Error('timed out waiting for the build to start');
    var q = read(queue);
    if (q.cancelled) throw new Error('the build was cancelled in the queue');
    if (q.executable) {
      out.buildUrl = q.executable.url;
      out.buildNumber = q.executable.number;
    } else sleep(3);
  }
  var build = here(out.buildUrl, '/job/');
  for (;;) {
    if (Date.now() > deadline) throw new Error('timed out waiting for the build to finish');
    var b = read(build);
    if (!b.building && b.result) {
      out.result = b.result;
      out.durationMs = b.duration;
      return out;
    }
    sleep(5);
  }
}
