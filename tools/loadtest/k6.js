// Simple load test of the main read endpoints.
//   k6 run -e BASE=http://localhost:8080 -e EMAIL=admin@example.com -e PASSWORD=... tools/loadtest/k6.js
// Start the API with a high RATE_LIMIT_PER_MIN (e.g. 1000000) so the limiter does not mask latency;
// the limiter itself is covered by unit/API tests.
import http from 'k6/http';
import { check, group } from 'k6';

const BASE = __ENV.BASE || 'http://localhost:8080';

export const options = {
  scenarios: {
    reads: {
      executor: 'ramping-vus',
      stages: [
        { duration: '10s', target: 20 },
        { duration: '30s', target: 50 },
        { duration: '10s', target: 0 },
      ],
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<300'],
    'http_req_duration{endpoint:health}': ['p(95)<50'],
  },
};

export function setup() {
  const r = http.post(`${BASE}/api/v1/auth/login`, JSON.stringify({ email: __ENV.EMAIL, password: __ENV.PASSWORD }), { headers: { 'Content-Type': 'application/json' } });
  check(r, { 'login ok': (x) => x.status === 200 });
  return { token: r.json('access_token') };
}

export default function (d) {
  const h = { headers: { Authorization: `Bearer ${d.token}` } };
  const get = (name, path) => {
    const r = http.get(`${BASE}/api/v1${path}`, { ...h, tags: { endpoint: name } });
    check(r, { [`${name} 200`]: (x) => x.status === 200 });
  };
  group('reads', () => {
    get('health', '/health');
    get('devices', '/devices?limit=20');
    get('lines', '/lines?limit=20&status=active');
    get('email', '/email/accounts?limit=20');
    get('users', '/users?limit=20&q=a');
    get('audit', '/logs/audit?limit=20');
  });
}
