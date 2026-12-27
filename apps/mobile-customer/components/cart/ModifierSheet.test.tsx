import { jest, it, expect } from '@jest/globals';
import React from 'react';
import { act, create } from 'react-test-renderer';
import { ModifierSheet } from './ModifierSheet';
jest.mock('react-native-css-interop/jsx-runtime', () => require('react/jsx-runtime'));
jest.mock('react-native-css-interop/jsx-dev-runtime', () => require('react/jsx-dev-runtime'));
jest.mock('../../hooks/useDeliveryQuote', () => ({ useDeliveryQuote: (id: string, input: { subtotal: number }) => ({
  data: id === 'chef' && input.subtotal === 15.5 ? { total: 17.05 } : undefined,
}) }));
jest.mock('react-native-safe-area-context', () => ({ SafeAreaView: 'SafeAreaView' }));
jest.mock('react-native', () => ({
  Platform: { OS: 'ios' }, Modal: 'Modal', ScrollView: 'ScrollView', View: 'View', Text: 'Text',
  Pressable: ({ children, ...rest }: any) => require('react').createElement('Pressable', rest, typeof children === 'function' ? children({ pressed: false }) : children),
}));
jest.mock('lucide-react-native', () => ({ Check: 'Check', Minus: 'Minus', Plus: 'Plus', X: 'X' }));
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
it('prices thali sizes and the pay button in kitchen currency', async () => {
  let sheet!: ReturnType<typeof create>;
  await act(async () => {
    sheet = create(<ModifierSheet visible currency="AUD" onClose={jest.fn()} onConfirm={jest.fn()}
      item={{ id: 'meal', name: 'Thali', chefId: 'chef', price: 12.5, isAvailable: true,
        modifierGroups: [{ id: 'size', name: 'Size', required: true, minSelect: 1, maxSelect: 1,
          options: [{ id: 'med', name: 'Medium', isAvailable: true, priceDelta: 3 }] }] }} />);
  });
  await act(async () => { sheet.root.findByProps({ accessibilityLabel: 'Medium, +$3' }).props.onPress(); });
  expect(JSON.stringify(sheet.toJSON())).toContain('$17.05');
  expect(JSON.stringify(sheet.toJSON())).not.toContain('₹');
  await act(async () => sheet.unmount());
});
