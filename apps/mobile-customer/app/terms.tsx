import terms from '@homechef/mobile-shared/customer-terms.json';
import { LegalScreen } from '../components/legal/LegalScreen';

export default function TermsScreen() {
  return <LegalScreen {...terms} />;
}
