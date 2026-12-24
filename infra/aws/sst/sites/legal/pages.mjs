import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { join } from 'node:path';

const shared = name => JSON.parse(readFileSync(new URL('../../../../../packages/mobile-shared/src/' + name + '.json', import.meta.url), 'utf8'));
const pages = {
  privacy: shared('privacy'),
  terms: shared('customer-terms'),
  support: {
    title: 'Fe3dr support',
    intro: 'Get help with Fe3dr Customer, Fe3dr Vendor, Fe3dr Delivery or Fe3dr Admin. You can contact us without signing in.',
    sections: [
      { heading: 'Contact support', paragraphs: [
        'Email support@fe3dr.com. Tell us which app you use, what happened and when. For an order, include the order number. For a technical problem, include your device and app version.',
        'Never send passwords, sign-in codes, full card numbers or identity documents by email.'
      ] },
      { heading: 'Orders and payments', paragraphs: [
        'In Fe3dr Customer, open your order and report the issue. For missing items, delivery issues, refunds, kitchen verification or payout questions, you can also contact support by email.'
      ] },
      { heading: 'Access and privacy', paragraphs: [
        'If you cannot sign in, tell us which sign-in method you chose. For privacy complaints, contact grievance@fe3dr.com. For deletion, follow the account deletion instructions below.'
      ] }
    ]
  },
  'account-deletion': {
    title: 'Delete your Fe3dr account',
    intro: 'You can request deletion of your account and associated personal data without installing the app or signing in. Pausing your account does not delete it.',
    sections: [
      { heading: 'Request deletion by email', paragraphs: [
        'Email support@fe3dr.com from the address registered with Fe3dr. Include the app name and say whether you want your account deleted or only specific data removed. If you lost access to that address, tell support so we can verify ownership another way.',
        'We may ask you to confirm ownership or finish open orders, payouts or disputes. Do not send identity documents, payment details, passwords or verification codes by email.'
      ] },
      { heading: 'Delete in the app', paragraphs: [
        'Fe3dr Customer — Open Profile and select Pause or delete account.',
        'Fe3dr Vendor — Open More, then Settings and select Pause or delete account.',
        'Fe3dr Delivery — Open Driver Settings and select Pause or Delete Account.',
        'Select Delete account, enter your registered email and confirm. For Fe3dr Admin, contact support or your organization’s administrator.'
      ] },
      { heading: 'What happens to your information', paragraphs: [
        'When deletion is confirmed, your account becomes inactive. For new requests, we retain recoverable data for 90 days. Earlier requests keep the deadline shown at the time. Contact support if you need help restoring access or want to request earlier erasure.',
        'After the recovery period, scheduled processing removes or de-identifies eligible account details, saved addresses, profile information, uploads and activity. We can retain financial and invoice records for legal and tax requirements and records needed for unresolved disputes or safety obligations. Other users may still have their own copies of shared content.'
      ] }
    ]
  }
};
const escape = text => text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
const paragraph = text => '<p>' + escape(text)
  .replace(/(support|grievance)@fe3dr\.com/g, '<a href="mailto:$&">$&</a>')
  .replace('https://fe3dr.com/account-deletion', '<a href="/account-deletion">account deletion</a>') + '</p>';

export function render(slug) {
  const {title, intro, sections, lastUpdated} = pages[slug];
  const links = '<nav><a href="/privacy">Privacy Policy</a><a href="/account-deletion">Account deletion</a><a href="/support">Support</a><a href="/terms">Customer terms</a></nav>';
  const action = slug === 'account-deletion' ? '<p><a class="action" href="mailto:support@fe3dr.com?subject=Delete%20my%20Fe3dr%20account">Request account deletion</a></p><p><a href="mailto:support@fe3dr.com?subject=Remove%20specific%20Fe3dr%20data">Request deletion of specific data</a></p>' : '';
  return `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>${escape(title)} · Fe3dr</title>
<style>body{max-width:44rem;margin:auto;padding:2rem 6vw 4rem;color:#282921;background:#fffcf6;font:1.08rem/1.65 system-ui,sans-serif}a{color:#295739;text-underline-offset:3px}nav{display:flex;gap:.6rem 1.2rem;flex-wrap:wrap;font-size:.94rem;padding:1rem 0;border-bottom:1px solid #d7d7ca}h1,h2{font-family:Georgia,serif;line-height:1.12;letter-spacing:-.025em}h1{font-size:clamp(2.2rem,6vw,3.6rem);margin-bottom:1rem}h2{font-size:1.75rem;margin-top:2rem}.brand{font:bold 2rem Georgia;color:#9e3817;text-decoration:none}.action{display:inline-block;padding:.7rem 1rem;background:#28543a;color:white;border-radius:.6rem}footer{margin-top:3rem;border-top:1px solid #d7d7ca}p{overflow-wrap:anywhere}</style>
<header><a class="brand" href="/">Fe3dr</a>${links}</header><main><h1>${escape(title)}</h1>${lastUpdated ? '<small>Last updated ' + escape(lastUpdated) + '</small>' : ''}${paragraph(intro)}
${sections.map(({heading,paragraphs}, i) => '<section><h2>' + escape(heading) + '</h2>' + paragraphs.map(paragraph).join('') + (i === 0 ? action : '') + '</section>').join('')}
</main><footer>${links}<p>Fe3dr · Tesserix Pty Ltd · ACN 694 070 865</p></footer></html>`;
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const dir = process.argv[2];
  mkdirSync(dir, {recursive:true});
  for (const slug of Object.keys(pages)) writeFileSync(join(dir, slug + '.html'), render(slug));
}
