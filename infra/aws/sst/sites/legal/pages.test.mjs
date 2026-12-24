import assert from 'node:assert/strict';
import test from 'node:test';
import { render } from './pages.mjs';

test('store links provide readable, signed-out help and actionable deletion', () => {
  for (const page of ['privacy', 'support', 'terms', 'account-deletion']) {
    const html = render(page);
    assert.match(html, /<h1>[^<]+<\/h1>/);
    assert.match(html, /Fe3dr/);
    assert.match(html, /href="\/privacy"/);
    assert.match(html, /href="\/account-deletion"/);
    assert.doesNotMatch(html, /<script|DRAFT|placeholder|TBD|not yet in force/i);
  }
  assert.match(render('support'), /mailto:support@fe3dr.com/);
  const deletion = render('account-deletion');
  assert.match(deletion, /mailto:support@fe3dr.com\?subject=Delete/);
  for (const term of ['Customer', 'Vendor', 'Delivery', '90 days', 'financial', 'request']) {
    assert.ok(deletion.includes(term), term);
  }
});

test('the policy describes the actual mobile data lifecycle', () => {
  const text = render('privacy');
  for (const term of ['Tesserix Pty Ltd', 'Fe3dr Admin', 'background', 'PostHog', 'AWS',
    'OCR', 'location', '90 days', 'grievance@fe3dr.com', 'support@fe3dr.com']) {
    assert.ok(text.includes(term), term);
  }
});
