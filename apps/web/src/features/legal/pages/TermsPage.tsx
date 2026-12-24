import { useEffect } from 'react';

export default function TermsPage() {
  useEffect(() => {
    window.location.replace('/terms.html');
  }, []);

  return <a href="/terms.html">Open Fe3dr customer terms</a>;
}
