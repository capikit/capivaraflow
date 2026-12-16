// One script for every step of the module (input.step says which).
// Asking by city name is deprecated in the weather API, so names go through
// the geocoding API first and the weather is asked by coordinates.
var API = 'https://api.openweathermap.org';

function call(input, path, query) {
  query.appid = String(input.credential.key || '').trim();
  var r = http.request({ method: 'GET', url: API + path, query: query, headers: { Accept: 'application/json' } });
  var b = r.body && typeof r.body === 'object' ? r.body : {};
  if (r.status === 401) throw new Error('OpenWeather refused the key (401): check it, or wait for a new key to start working');
  if (r.status >= 400) throw new Error('OpenWeather answered ' + r.status + ': ' + (b.message || JSON.stringify(r.body || '').slice(0, 300)));
  return r.body;
}

function places(input, name, limit) {
  var found = call(input, '/geo/1.0/direct', { q: name, limit: limit });
  return Array.isArray(found) ? found : [];
}

function where(input) {
  var p = input.params, name = String(p.place || '').trim();
  if (name) {
    var first = places(input, name, 1)[0];
    if (!first) throw new Error('OpenWeather knows no place called ' + name);
    return { lat: first.lat, lon: first.lon };
  }
  var lat = String(p.lat == null ? '' : p.lat).trim(), lon = String(p.lon == null ? '' : p.lon).trim();
  if (lat === '' || lon === '' || isNaN(Number(lat)) || isNaN(Number(lon))) throw new Error('give a place, or a latitude and a longitude');
  return { lat: Number(lat), lon: Number(lon) };
}

function when(unix) {
  return unix ? new Date(unix * 1000).toISOString() : '';
}

function sky(x) {
  var w = (x.weather || [])[0] || {}, m = x.main || {};
  return {
    condition: w.main || '', description: w.description || '', icon: w.icon || '',
    temperature: m.temp, feelsLike: m.feels_like, min: m.temp_min, max: m.temp_max, humidity: m.humidity
  };
}

function merge(a, b) {
  Object.keys(b).forEach(function (k) { a[k] = b[k]; });
  return a;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'geocode') {
    var name = String(p.place || '').trim();
    if (!name) throw new Error('give the name of a place');
    var limit = Math.max(1, Math.min(Number(p.limit) || 5, 5));
    return places(input, name, limit).map(function (g) {
      var local = {};
      Object.keys(g.local_names || {}).forEach(function (k) { if (k !== 'ascii' && k !== 'feature_name') local[k] = g.local_names[k]; });
      return { name: g.name || '', state: g.state || '', country: g.country || '', lat: g.lat, lon: g.lon, localNames: local };
    });
  }
  var at = where(input);
  var q = { lat: at.lat, lon: at.lon, units: p.units || 'metric' };
  if (String(p.lang || '').trim()) q.lang = String(p.lang).trim();
  if (input.step === 'current') {
    var c = call(input, '/data/2.5/weather', q) || {};
    var m = c.main || {}, wind = c.wind || {}, sys = c.sys || {}, coord = c.coord || {};
    return merge({ place: c.name || '', country: sys.country || '', lat: coord.lat, lon: coord.lon, time: when(c.dt) }, merge(sky(c), {
      pressure: m.pressure, windSpeed: wind.speed, windDirection: wind.deg, clouds: (c.clouds || {}).all,
      rain: Number((c.rain || {})['1h'] || 0), snow: Number((c.snow || {})['1h'] || 0), sunrise: when(sys.sunrise), sunset: when(sys.sunset)
    }));
  }
  // forecast
  q.cnt = Math.max(1, Math.min(Number(p.limit) || 40, 40));
  var f = call(input, '/data/2.5/forecast', q) || {};
  var city = f.city || {};
  return (f.list || []).map(function (x) {
    return merge({ place: city.name || '', country: city.country || '', time: when(x.dt) }, merge(sky(x), {
      windSpeed: (x.wind || {}).speed, clouds: (x.clouds || {}).all, chanceOfRain: Number(x.pop || 0),
      rain: Number((x.rain || {})['3h'] || 0), snow: Number((x.snow || {})['3h'] || 0)
    }));
  });
}
