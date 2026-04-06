import http from 'k6/http';
import { check, sleep } from 'k6';

const baseUrl = __ENV.BASE_URL || 'http://localhost:8081';
const customerCount = Number(__ENV.CUSTOMER_COUNT || 100000);
const merchantCount = Number(__ENV.MERCHANT_COUNT || 1000);
const stage1Target = Number(__ENV.STAGE1_TARGET || 50);
const stage2Target = Number(__ENV.STAGE2_TARGET || 100);
const stage3Target = Number(__ENV.STAGE3_TARGET || 200);
const stage1Duration = __ENV.STAGE1_DURATION || '30s';
const stage2Duration = __ENV.STAGE2_DURATION || '60s';
const stage3Duration = __ENV.STAGE3_DURATION || '60s';
const rampDownDuration = __ENV.RAMP_DOWN_DURATION || '30s';

export const options = {
  scenarios: {
    mixed_stress: {
      executor: 'ramping-vus',
      stages: [
        { duration: stage1Duration, target: stage1Target },
        { duration: stage2Duration, target: stage2Target },
        { duration: stage3Duration, target: stage3Target },
        { duration: rampDownDuration, target: 0 }
      ],
      gracefulRampDown: '10s'
    }
  },
  thresholds: {
    http_req_failed: ['rate<0.05'],
    http_req_duration: ['p(95)<1000'],
    checks: ['rate>0.95']
  }
};

export function setup() {
  const health = http.get(`${baseUrl}/health`);
  check(health, {
    'health is 200 in setup': (r) => r.status === 200
  });

  return {
    baseUrl,
    customerCount,
    merchantCount
  };
}

export default function (data) {
  const headers = { 'Content-Type': 'application/json' };
  const payer = randomCustomer(data.customerCount);
  let beneficiary = randomCustomer(data.customerCount);
  if (beneficiary.id === payer.id) {
    beneficiary = randomCustomer(data.customerCount, payer.number + 1);
  }
  const merchant = randomMerchant(data.merchantCount);
  const requestID = `${__VU}-${__ITER}-${Date.now()}`;

  const p2pPayload = JSON.stringify({
    from_account_id: payer.accountID,
    to_account_id: beneficiary.accountID,
    from_vpa: payer.vpa,
    to_vpa: beneficiary.vpa,
    amount: 5 + (__ITER % 50),
    idempotency_key: `stress-p2p-${requestID}`,
    reference: `stress-p2p-${requestID}`
  });

  const p2p = http.post(`${data.baseUrl}/api/v1/payments/p2p`, p2pPayload, { headers });
  check(p2p, {
    'p2p accepted or completed': (r) => r.status === 200 || r.status === 202
  });

  if (__ITER % 2 === 0) {
    const p2mPayload = JSON.stringify({
      from_account_id: payer.accountID,
      merchant_id: merchant.accountID,
      from_vpa: payer.vpa,
      merchant_vpa: merchant.vpa,
      merchant_name: merchant.name,
      amount: 10 + (__ITER % 90),
      idempotency_key: `stress-p2m-${requestID}`,
      reference: `stress-p2m-${requestID}`
    });

    const p2m = http.post(`${data.baseUrl}/api/v1/payments/p2m`, p2mPayload, { headers });
    check(p2m, {
      'p2m accepted or completed': (r) => r.status === 200 || r.status === 202
    });
  }

  if (__ITER % 5 === 0) {
    const status = http.get(`${data.baseUrl}/api/v1/accounts?user_id=${payer.userID}`);
    check(status, {
      'account lookup is 200': (r) => r.status === 200
    });
  }

  sleep(1);
}

function randomCustomer(total, override) {
  const number = override ? normalize(override, total) : rand(1, total);
  const suffix = pad(number);
  return {
    id: `user-customer-${suffix}`,
    userID: `user-customer-${suffix}`,
    accountID: `acc-customer-${suffix}`,
    vpa: `customer${suffix}@upi`
  };
}

function randomMerchant(total) {
  const number = rand(1, total);
  const suffix = pad(number);
  return {
    userID: `user-merchant-${suffix}`,
    accountID: `acc-merchant-${suffix}`,
    vpa: `merchant${suffix}@upi`,
    name: `Merchant ${suffix}`
  };
}

function rand(min, max) {
  return Math.floor(Math.random() * (max - min + 1)) + min;
}

function pad(value) {
  return String(value).padStart(6, '0');
}

function normalize(value, total) {
  if (value > total) {
    return 1;
  }
  if (value < 1) {
    return 1;
  }
  return value;
}
