// Run-O-Matic Garmin relay for Cloudflare Workers.
//
// It answers the same requests as the helper, from any device. Run your own copy with your own Garmin key:
// Garmin's personal keys are for tools you run yourself, so do not share a relay with other people.
//
// It needs two secrets: GARMIN_KEY (your Garmin personal key) and ACCESS_CODE (a long random code, 16
// characters or more, that you also enter in Run-O-Matic).

const GARMIN = 'https://personal.connectapi.garmin.com';
const TOKEN = '/personalapitoken-service/personal-api/personal-api-key/token';
const CORS = { 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Headers': 'X-ROM-Code', 'Access-Control-Max-Age': '86400', 'Cache-Control': 'no-store' };
const NUM = /^\d{1,20}$/, DAY = /^\d{4}-\d\d-\d\d$/;

const reply = (status, body) => new Response(JSON.stringify(body), { status, headers: { ...CORS, 'Content-Type': 'application/json' } });
class Problem extends Error { constructor(status, message) { super(message); this.status = status; } }

async function same(a, b) {
  const [x, y] = await Promise.all([a, b].map(async s => new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(s)))));
  let d = 0;
  for (let i = 0; i < x.length; i++) d |= x[i] ^ y[i];
  return d === 0;
}

let token = null;           // kept while this copy of the worker is alive
async function bearer(key, fresh) {
  if (!fresh && token && token.expires - 60 > Date.now() / 1000) return token.value;
  const r = await fetch(GARMIN + TOKEN, { method: 'POST', headers: { Accept: '*/*', Authorization: `ApiKey ${key}` } });
  if (r.status === 429) throw new Problem(429, 'Garmin asks to slow down. Try again in a while.');
  if (r.status >= 500) throw new Problem(502, `Garmin has a problem right now (${r.status}). Try again later.`);
  if (!r.ok) throw new Problem(401, 'Garmin didn’t accept the key. It may have expired. Update GARMIN_KEY in your relay.');
  const value = (await r.text()).trim();
  let expires = 0;
  try { expires = JSON.parse(atob(value.split('.')[1].replace(/-/g, '+').replace(/_/g, '/'))).exp; } catch (e) {}
  if (!expires) throw new Problem(502, 'Garmin’s sign-in answer wasn’t understood.');
  token = { value, expires };
  return value;
}

function garminPath(u) {
  const q = k => u.searchParams.get(k) || '';
  if (u.pathname === '/rom/activities' && NUM.test(q('start')) && NUM.test(q('limit')) && DAY.test(q('startDate')) && DAY.test(q('endDate'))) {
    return '/activitylist-service/activities/search/activities?' + new URLSearchParams({ activityType: 'running', start: q('start'), limit: q('limit'), startDate: q('startDate'), endDate: q('endDate') });
  }
  if (u.pathname === '/rom/vo2' && DAY.test(q('from')) && DAY.test(q('to'))) return `/metrics-service/metrics/maxmet/daily/${q('from')}/${q('to')}`;
  const fit = /^\/rom\/fit\/(\d{1,20})$/.exec(u.pathname);
  return fit && `/download-service/files/activity/${fit[1]}`;
}

export default {
  async fetch(req, env) {
    const u = new URL(req.url);
    if (req.method === 'OPTIONS') return new Response(null, { status: 204, headers: CORS });
    if (req.method !== 'GET') return reply(405, { message: 'this relay only reads.' });
    if (!env.ACCESS_CODE || env.ACCESS_CODE.length < 16) return reply(500, { message: 'the relay needs an ACCESS_CODE of at least 16 characters.' });
    if (!await same(req.headers.get('X-ROM-Code') || '', env.ACCESS_CODE)) return reply(401, { message: 'the code doesn’t match the relay’s ACCESS_CODE.' });
    if (u.pathname === '/rom/status') return reply(200, { ready: !!env.GARMIN_KEY, version: '1.0' });
    const path = garminPath(u);
    if (!path) return reply(404, { message: 'the relay doesn’t know that request.' });
    if (!env.GARMIN_KEY) return reply(401, { message: 'the relay has no GARMIN_KEY yet.' });
    try {
      for (let again = 0; ; again++) {
        const r = await fetch(GARMIN + path, { headers: { Accept: '*/*', Authorization: `Bearer ${await bearer(env.GARMIN_KEY, again)}` } });
        if (r.status === 401 && !again) continue;
        if (r.status === 429) throw new Problem(429, 'Garmin asks to slow down. Try again in a while.');
        if (r.status === 401 || r.status === 403) throw new Problem(403, 'Garmin refused this request for your key.');
        if (!r.ok) throw new Problem(502, `Garmin answered ${r.status}.`);
        if (r.status === 204) return reply(200, null);
        return new Response(r.body, { headers: { ...CORS, 'Content-Type': r.headers.get('Content-Type') || 'application/octet-stream' } });
      }
    } catch (e) {
      return reply(e.status || 502, { message: e.status ? e.message : 'couldn’t reach Garmin.' });
    }
  },
};
