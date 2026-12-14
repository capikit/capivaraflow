// Two requests: the latest release, then the commits between it and the
// default branch.
function execute(input) {
  var repo = input.params.repo;
  var headers = { Authorization: 'Bearer ' + input.credential.token, Accept: 'application/vnd.github+json' };
  var api = 'https://api.github.com/repos/' + repo;
  var rel = http.request({ method: 'GET', url: api + '/releases/latest', headers: headers });
  if (rel.status === 404) return { repo: repo, release: null, commits: [] };
  if (rel.status >= 400) throw new Error('GitHub answered ' + rel.status);
  var meta = http.request({ method: 'GET', url: api, headers: headers });
  var cmp = http.request({
    method: 'GET',
    url: api + '/compare/' + rel.body.tag_name + '...' + meta.body.default_branch,
    headers: headers
  });
  var commits = (cmp.body.commits || []).map(function (c) {
    return { sha: c.sha.slice(0, 7), message: c.commit.message.split('\n')[0], author: c.commit.author.name };
  });
  return { repo: repo, release: rel.body.tag_name, publishedAt: rel.body.published_at, commits: commits };
}
