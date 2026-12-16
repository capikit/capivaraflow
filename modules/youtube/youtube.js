// One script for every step of the module (input.step says which).
var API = 'https://www.googleapis.com/youtube/v3/';

function call(input, path, query) {
  var r = http.request({ method: 'GET', url: API + path, query: query, headers: { Authorization: 'Bearer ' + input.credential.accessToken } });
  if (r.status >= 400) {
    var e = r.body && r.body.error;
    throw new Error('YouTube answered ' + r.status + ': ' + ((e && e.message) || JSON.stringify(r.body).slice(0, 300)));
  }
  return r.body || {};
}
function upTo(v, fallback, max) { return Math.max(1, Math.min(Number(v) || fallback, max)); }
// A video's id out of its address, or as given.
function videoId(v) {
  var s = String(v || '').trim();
  var m = s.match(/(?:[?&]v=|youtu\.be\/|\/shorts\/|\/embed\/|\/live\/)([\w-]{11})/);
  return m ? m[1] : s;
}
function thumb(sn) {
  var t = (sn && sn.thumbnails) || {};
  return (t.high || t.medium || t.default || {}).url || '';
}
function watch(id) { return id ? 'https://www.youtube.com/watch?v=' + id : ''; }
// A channel by its id (UC...), its handle (@name) or its address.
function channel(input, v, part) {
  var s = String(v || '').trim();
  var m = s.match(/\/channel\/(UC[\w-]{22})/) || s.match(/^(UC[\w-]{22})$/);
  var handle = s.match(/(@[^\/?#\s]+)/);
  var q = { part: part, maxResults: '1' };
  if (m) q.id = m[1];
  else if (handle) q.forHandle = handle[1];
  else if (s) q.forHandle = '@' + s;
  else q.mine = 'true';
  var c = (call(input, 'channels', q).items || [])[0];
  if (!c) throw new Error('no channel was found for ' + (s || 'this account'));
  return c;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'search') {
    var q = { part: 'snippet', type: 'video', q: p.query || '', maxResults: String(upTo(p.limit, 10, 50)), order: p.order || 'relevance' };
    if (p.channel) q.channelId = channel(input, p.channel, 'id').id;
    if (p.since) q.publishedAfter = new Date(p.since).toISOString();
    return (call(input, 'search', q).items || []).map(function (i) {
      var sn = i.snippet || {}, id = (i.id || {}).videoId;
      return { id: id, title: sn.title, description: sn.description, channel: sn.channelTitle, channelId: sn.channelId, publishedAt: sn.publishedAt, thumbnail: thumb(sn), url: watch(id) };
    });
  }
  if (input.step === 'channel') {
    var c = channel(input, p.channel, 'snippet,statistics'), sn = c.snippet || {}, st = c.statistics || {};
    return {
      id: c.id, title: sn.title, description: sn.description, handle: sn.customUrl || '', createdAt: sn.publishedAt, country: sn.country || '',
      subscribers: Number(st.subscriberCount || 0), views: Number(st.viewCount || 0), videos: Number(st.videoCount || 0),
      thumbnail: thumb(sn), url: 'https://www.youtube.com/channel/' + c.id
    };
  }
  if (input.step === 'channelVideos') {
    // Every channel has a playlist with all it published, newest first.
    var ch = channel(input, p.channel, 'contentDetails');
    var list = (((ch.contentDetails || {}).relatedPlaylists) || {}).uploads;
    if (!list) throw new Error('this channel has no published videos');
    return (call(input, 'playlistItems', { part: 'snippet,contentDetails', playlistId: list, maxResults: String(upTo(p.limit, 10, 50)) }).items || []).map(function (i) {
      var s = i.snippet || {}, id = (i.contentDetails || {}).videoId || (s.resourceId || {}).videoId;
      return { id: id, title: s.title, description: s.description, channel: s.channelTitle, channelId: s.channelId, publishedAt: (i.contentDetails || {}).videoPublishedAt || s.publishedAt, thumbnail: thumb(s), url: watch(id) };
    });
  }
  if (input.step === 'video') {
    var id = videoId(p.video);
    var v = (call(input, 'videos', { part: 'snippet,statistics,contentDetails', id: id }).items || [])[0];
    if (!v) throw new Error('no video was found for ' + id);
    var vs = v.snippet || {}, n = v.statistics || {};
    return {
      id: v.id, title: vs.title, description: vs.description, channel: vs.channelTitle, channelId: vs.channelId, publishedAt: vs.publishedAt,
      duration: (v.contentDetails || {}).duration || '', views: Number(n.viewCount || 0), likes: Number(n.likeCount || 0), comments: Number(n.commentCount || 0),
      tags: vs.tags || [], thumbnail: thumb(vs), url: watch(v.id)
    };
  }
  // comments
  var res = call(input, 'commentThreads', { part: 'snippet', videoId: videoId(p.video), maxResults: String(upTo(p.limit, 20, 100)), order: p.order || 'time', textFormat: 'plainText' });
  return (res.items || []).map(function (t) {
    var top = (t.snippet || {}).topLevelComment || {}, c = top.snippet || {};
    return { id: top.id || t.id, author: c.authorDisplayName, text: c.textDisplay, likes: Number(c.likeCount || 0), replies: Number((t.snippet || {}).totalReplyCount || 0), publishedAt: c.publishedAt, changedAt: c.updatedAt };
  });
}
