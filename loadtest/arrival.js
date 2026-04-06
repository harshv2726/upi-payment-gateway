import http from 'k6/http';
import { check } from 'k6';

const baseUrl = __ENV.BASE_URL || 'http://localhost:8081';
const customerCount = Number(__ENV.CUSTOMER_COUNT || 100000);
const merchantCount = Number(__ENV.MERCHANT_COUNT || 1000);
const rate = Number(__ENV.RATE || 800);
const duration = __ENV.DURATION || '60s';
const preAllocatedVUs = Number(__ENV.PRE_ALLOCATED_VUS || 400);
const maxVUs = Number(__ENV.MAX_VUS || 1200);

export const options = {
  scenarios: {
    fixed_arrival: {
      executor: 'constant-arrival-rate',
      rate,
      timeUnit: '1s',
      duration,
      preAllocatedVUs,
      maxVUs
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
  if (beneficiary.accountID === payer.accountID) {
    beneficiary = randomCustomer(data.customerCount, payer.number + 1);
  }
  const merchant = randomMerchant(data.merchantCount);
  const requestID = `${__VU}-${__ITER}-${Date.now()}`;

  const choose = __ITER % 10;
  if (choose < 5) {
    const p2pPayload = JSON.stringify({
      from_account_id: payer.accountID,
      to_account_id: beneficiary.accountID,
      from_vpa: payer.vpa,
      to_vpa: beneficiary.vpa,
      amount: 5 + (__ITER % 50),
      idempotency_key: `arrival-p2p-${requestID}`,
      reference: `arrival-p2p-${requestID}`
    });

    const response = http.post(`${data.baseUrl}/api/v1/payments/p2p`, p2pPayload, { headers });
    check(response, {
      'p2p accepted or completed': (r) => r.status === 200 || r.status === 202
    });
    return;
  }

  if (choose < 8) {
    const p2mPayload = JSON.stringify({
      from_account_id: payer.accountID,
      merchant_id: merchant.accountID,
      from_vpa: payer.vpa,
      merchant_vpa: merchant.vpa,
      merchant_name: merchant.name,
      amount: 10 + (__ITER % 90),
      idempotency_key: `arrival-p2m-${requestID}`,
      reference: `arrival-p2m-${requestID}`
    });

    const response = http.post(`${data.baseUrl}/api/v1/payments/p2m`, p2mPayload, { headers });
    check(response, {
      'p2m accepted or completed': (r) => r.status === 200 || r.status === 202
    });
    return;
  }

  const response = http.get(`${data.baseUrl}/api/v1/accounts?user_id=${payer.userID}`);
  check(response, {
    'account lookup is 200': (r) => r.status === 200
  });
}

function randomCustomer(total, override) {
  const number = override ? normalize(override, total) : rand(1, total);
  const suffix = pad(number);
  return {
    number,
    userID: `user-customer-${suffix}`,
    accountID: `acc-customer-${suffix}`,
    vpa: `customer${suffix}@upi`
  };
}

function randomMerchant(total) {
  const number = rand(1, total);
  const suffix = pad(number);
  return {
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
