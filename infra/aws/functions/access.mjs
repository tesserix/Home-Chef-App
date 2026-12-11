// This dedicated development pool never issues tokens for other identities.
const emails = new Set(['samyak.rout@gmail.com', 'mahesh.sangawar@gmail.com']);
export async function handler(event) {
  const attributes = event?.request?.userAttributes;
  const email = typeof attributes?.email === 'string' ? attributes.email.trim().toLowerCase() : '';
  const verified = attributes?.email_verified === 'true' || attributes?.email_verified === true;
  const externalSignup = event?.triggerSource === 'PreSignUp_ExternalProvider' && event?.userName?.startsWith('Google_');
  let googleIdentity = false;
  try {
    const identities = JSON.parse(attributes?.identities ?? '[]');
    googleIdentity = Array.isArray(identities) && identities.some(identity => identity?.providerName === 'Google');
  } catch { /* malformed provider claims fail closed */ }
  const tokenRequest = typeof event?.triggerSource === 'string' && event.triggerSource.startsWith('TokenGeneration_');
  if (!emails.has(email) || !verified || !(externalSignup || (tokenRequest && googleIdentity))) {
    throw new Error('Development access not authorized');
  }
  if (externalSignup) event.response = { ...event.response, autoConfirmUser: true, autoVerifyEmail: true };
  return event;
}
