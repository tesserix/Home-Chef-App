import policy from '@homechef/mobile-shared/privacy.json';
import { LegalScreen } from '../components/legal/LegalScreen';

export default function PrivacyScreen() {
  return <LegalScreen {...policy} />;
}
