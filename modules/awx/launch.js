function execute(input) {
  var p = input.params, c = input.credential;
  var base = String(c.url).trim().replace(/\/+$/, '');
  var headers = { Authorization: 'Bearer ' + String(c.token).trim() };
  var body = {};
  if (p.extraVars) body.extra_vars = p.extraVars;
  if (p.limit) body.limit = String(p.limit);
  var res = http.request({
    method: 'POST',
    url: base + '/api/v2/job_templates/' + encodeURIComponent(p.templateId) + '/launch/',
    headers: headers,
    body: body
  });
  if (res.status >= 300)
    throw new Error('HTTP ' + res.status + ': ' + JSON.stringify(res.body).slice(0, 500));
  var made = res.body || {};
  var id = String(made.job || made.id);
  var out = { jobId: id, status: made.status, url: base + '/#/jobs/playbook/' + id };
  if (!p.wait) return out;

  var deadline = Date.now() + (p.timeout > 0 ? p.timeout : 60) * 60000;
  var ended = ['successful', 'failed', 'error', 'canceled'];
  for (;;) {
    if (Date.now() > deadline) throw new Error('timed out waiting for the AWX job');
    var job = http.request({ method: 'GET', url: base + '/api/v2/jobs/' + id + '/', headers: headers }).body || {};
    if (ended.indexOf(job.status) >= 0) {
      out.status = job.status;
      out.failed = job.failed;
      out.elapsed = job.elapsed;
      break;
    }
    sleep(5);
  }
  if (p.includeOutput) {
    try {
      out.stdout = http.request({
        method: 'GET', url: base + '/api/v2/jobs/' + id + '/stdout/', query: { format: 'txt' },
        headers: headers, text: true, maxBytes: 2 * 1024 * 1024
      }).body;
    } catch (e) {
      console.log('the job\'s output could not be read: ' + e.message);
    }
  }
  return out;
}
