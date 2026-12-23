import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
for(const app of ['web','vendor-portal','delivery-portal']){
  test(app+' uses same-origin Google login and cookie sessions',()=>{
    const read = path=>readFileSync(new URL('../../../apps/'+app+'/src/'+path,import.meta.url),'utf8');
    const svc=read('features/auth/services/auth-service.ts');
    assert.match(svc,/\/auth\/login/);
    assert.match(svc,/\/auth\/session/);
    assert.doesNotMatch(svc,/firebase\/auth|zitadel|sendPasswordReset|password-reset/i);
    const login=read('features/auth/pages/LoginPage.tsx');
    assert.match(login,/Continue with Google/);
    assert.doesNotMatch(login,/forgot-password|loginWithEmail/);
  });
}

test('CI cannot promote the legacy Kargo deployment branch', async () => {
  const {readdirSync} = await import('node:fs');
  const workflows = new URL('../../../.github/workflows/', import.meta.url);
  for (const name of readdirSync(workflows).filter(n => /\.ya?ml$/.test(n))) {
    assert.doesNotMatch(readFileSync(new URL(name, workflows), 'utf8'), /git push .*refs\/heads\/deploy\b/, name);
  }
});
