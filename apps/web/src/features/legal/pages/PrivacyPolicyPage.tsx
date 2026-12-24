import { useEffect } from 'react';

export default function PrivacyPolicyPage() {
  useEffect(() => {
    window.location.replace('/privacy.html');
  }, []);

  return <a href="/privacy.html">Open Fe3dr privacy policy</a>;
}
