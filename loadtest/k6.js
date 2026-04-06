import http from 'k6/http';
import { check, sleep } from 'k6';

const baseUrl = __ENV.BASE_URL || 'http://localhost:8081';

export const options = {
  scenarios: {
    payments_load: {
      executor: 'ramping-vus',
      stages: [
        { duration: '20s', target: 10 },
        { duration: '40s', target: 25 },
        { duration: '20s', target: 0 }
      ],
      gracefulRampDown: '5s'
    }
  },
  thresholds: {
    http_req_failed: ['rate<0.05'],
    http_req_duration: ['p(95)<750'],
    checks: ['rate>0.95']
  }
};

export function setup() {
  const seedResponse = http.post(`${baseUrl}/api/v1/dev/seed`);

  check(seedResponse, {
    'seed status is 200': (r) => r.status === 200
  });

  return {
    baseUrl,
    accounts: {
      alice: 'acc-alice',
      bob: 'acc-bob',
      merchant: 'acc-merchant'
    },
    vpas: {
      alice: 'alice@upi',
      bob: 'bob@upi',
      merchant: 'freshmart@upi'
    }
  };
}

export default function (data) {
  const id = `${__VU}-${__ITER}-${Date.now()}`;
  const headers = { 'Content-Type': 'application/json' };

  const health = http.get(`${data.baseUrl}/health`);
  check(health, {
    'health is 200': (r) => r.status === 200
  });

  const p2pPayload = JSON.stringify({
    from_account_id: data.accounts.alice,
    to_account_id: data.accounts.bob,
    from_vpa: data.vpas.alice,
    to_vpa: data.vpas.bob,
    amount: 10 + (__ITER % 20),
    idempotency_key: `p2p-${id}`,
    reference: `load-p2p-${id}`
  });

  const p2p = http.post(`${data.baseUrl}/api/v1/payments/p2p`, p2pPayload, { headers });
  check(p2p, {
    'p2p status is 200': (r) => r.status === 200,
    'p2p returned transaction id': (r) => {
      const body = r.json();
      return body && body.id;
    }
  });

  if (p2p.status === 200) {
    const txID = p2p.json('id');
    const status = http.get(`${data.baseUrl}/api/v1/transactions/status?id=${txID}`);
    check(status, {
      'transaction status is 200': (r) => r.status === 200
    });
  }

  if (__ITER % 3 === 0) {
    const p2mPayload = JSON.stringify({
      from_account_id: data.accounts.alice,
      merchant_id: data.accounts.merchant,
      from_vpa: data.vpas.alice,
      merchant_vpa: data.vpas.merchant,
      merchant_name: 'Fresh Mart',
      amount: 15 + (__ITER % 30),
      idempotency_key: `p2m-${id}`,
      reference: `load-p2m-${id}`
    });

    const p2m = http.post(`${data.baseUrl}/api/v1/payments/p2m`, p2mPayload, { headers });
    check(p2m, {
      'p2m status is 200': (r) => r.status === 200
    });
  }

  if (__ITER % 10 === 0) {
    const accounts = http.get(`${data.baseUrl}/api/v1/accounts?user_id=user-alice`);
    check(accounts, {
      'accounts list is 200': (r) => r.status === 200
    });
  }

  sleep(1);
}
