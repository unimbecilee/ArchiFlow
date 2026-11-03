import http from 'k6/http';
import { check, sleep } from 'k6';

export const options = {
  stages: [
    { duration: '30s', target: 10 },
    { duration: '1m', target: 50 },
    { duration: '30s', target: 0 },
  ],
  thresholds: {
    http_req_duration: ['p(95)<500'],
    http_req_failed: ['rate<0.01'],
  },
};

const BASE_URL = __ENV.API_URL || 'http://localhost:5010';

export default function () {
  const password = __ENV.ADMIN_PASSWORD || __ENV.PASSWORD || '';
  if (!password) {
    throw new Error('Set ADMIN_PASSWORD (or PASSWORD) for k6 login tests');
  }
  const payload = JSON.stringify({
    email: __ENV.ADMIN_EMAIL || 'admin@archiflow.local',
    password,
  });

  const params = {
    headers: { 'Content-Type': 'application/json' },
  };

  const res = http.post(`${BASE_URL}/api/auth/login`, payload, params);
  check(res, {
    'login status 200': (r) => r.status === 200,
    'has access token': (r) => r.json('token.access_token') !== '',
    'has refresh token cookie': (r) => r.cookies['archiflow_refresh'] !== undefined,
  });

  sleep(1);
}