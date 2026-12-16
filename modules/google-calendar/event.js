// Creates an event, or changes one (the updateEvent step).
function when(v, tz) {
  v = String(v);
  if (/^\d{4}-\d{2}-\d{2}$/.test(v)) return { date: v };
  var o = { dateTime: v };
  if (tz) o.timeZone = tz;
  return o;
}
function later(start) {
  if (start.date) return { date: start.date };
  var m = String(start.dateTime).match(/^(.*?)(Z|[+-]\d{2}:\d{2})?$/);
  var d = new Date(start.dateTime);
  if (isNaN(d.getTime()) || !m[2]) {
    // No offset: move the hour as written, in the agenda's own zone.
    var t = String(start.dateTime).match(/^(\d{4}-\d{2}-\d{2})T(\d{2})(.*)$/);
    if (!t) throw new Error('start must look like 2027-01-05T14:00:00 or 2027-01-05');
    if (Number(t[2]) >= 23) throw new Error('give the end of an event that starts at 23h or later');
    var h = Number(t[2]) + 1;
    return { dateTime: t[1] + 'T' + (h < 10 ? '0' : '') + h + t[3], timeZone: start.timeZone };
  }
  return { dateTime: new Date(d.getTime() + 3600000).toISOString() };
}
function execute(input) {
  var p = input.params, ev = {};
  if (p.title) ev.summary = p.title;
  if (p.description) ev.description = p.description;
  if (p.place) ev.location = p.place;
  if (p.guests) ev.attendees = String(p.guests).split(',').map(function (s) { return { email: s.trim() }; }).filter(function (a) { return a.email; });
  if (p.start) ev.start = when(p.start, p.timezone);
  if (p.end) ev.end = when(p.end, p.timezone);
  else if (ev.start && input.step !== 'updateEvent') ev.end = later(ev.start);
  var base = 'https://www.googleapis.com/calendar/v3/calendars/' + encodeURIComponent(p.calendar || 'primary') + '/events';
  var change = input.step === 'updateEvent';
  var r = http.request({ method: change ? 'PATCH' : 'POST', url: change ? base + '/' + p.id : base,
    headers: { Authorization: 'Bearer ' + input.credential.accessToken }, body: ev });
  if (r.status >= 400) throw new Error('Google Calendar answered ' + r.status + ': ' + JSON.stringify(r.body).slice(0, 300));
  var b = r.body;
  return { id: b.id, url: b.htmlLink, start: (b.start || {}).dateTime || (b.start || {}).date, end: (b.end || {}).dateTime || (b.end || {}).date };
}
