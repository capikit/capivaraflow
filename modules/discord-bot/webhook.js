function execute(input) {
  var body = { content: String(input.params.text) };
  var extra = input.params.extra;
  if (extra && typeof extra === 'object' && !Array.isArray(extra)) Object.assign(body, extra);
  var res = http.request({ method: 'POST', url: String(input.credential.url).trim(), body: body });
  if (res.status >= 300)
    throw new Error('HTTP ' + res.status + ': ' + JSON.stringify(res.body).slice(0, 500));
  return { sent: true, status: res.status };
}
