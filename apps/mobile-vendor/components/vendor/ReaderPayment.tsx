import { useRef, useState } from 'react';
import { Pressable, Text, TextInput, View } from 'react-native';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';

type ReaderResult = { status: 'pending'; amount: number } | { status: 'completed' };

export function ReaderPayment() {
  const [open, setOpen] = useState(false);
  const [number, setNumber] = useState('');
  const sending = useRef(false);
  const cache = useQueryClient();
  const available = useQuery({
    queryKey: ['stripe-reader'],
    queryFn: async () => (await api.get<{ available: boolean }>('/chef/stripe/reader')).data.available,
    retry: false,
  });
  const payment = useMutation({
    mutationFn: async (checkOnly: boolean) => (await api.post<ReaderResult>('/chef/stripe/reader', { orderNumber: number.trim(), checkOnly })).data,
    onSuccess: (result) => {
      if (result.status === 'completed') void cache.invalidateQueries({ queryKey: ['chef', 'orders'] });
    },
    onSettled: () => { sending.current = false; },
    retry: false,
  });
  if (!available.data) return null;
  return (
    <View style={{ gap: 8 }}>
      <Pressable accessibilityRole="button" accessibilityState={{ expanded: open }} onPress={() => setOpen(!open)}>
        <Text style={{ paddingVertical: 12, fontWeight: '600' }}>{open ? 'Close reader' : 'Collect on reader'}</Text>
      </Pressable>
      {open && <>
        <Text>Enter the pickup order number shown on the customer’s phone.</Text>
        <TextInput accessibilityLabel="Pickup order number" autoCapitalize="characters" autoCorrect={false}
          editable={!payment.isPending} value={number} placeholder="Order number"
          onChangeText={(value) => { setNumber(value); payment.reset(); }}
          style={{ borderWidth: 1, borderColor: '#878781', borderRadius: 8, padding: 12 }} />
        <Pressable accessibilityRole="button" disabled={!number.trim() || payment.isPending}
          onPress={() => {
            if (!sending.current) { sending.current = true; payment.mutate(Boolean(payment.data)); }
          }} style={{ paddingVertical: 12 }}>
          <Text style={{ fontWeight: '600' }}>{payment.isPending ? 'Checking…' : payment.data ? 'Check payment' : 'Send to reader'}</Text>
        </Pressable>
        {payment.isError && <Text accessibilityRole="alert">No confirmation. Check the order number and reader before retrying.</Text>}
        {payment.data && <Text accessibilityLiveRegion="polite">{payment.data.status === 'completed' ? 'Payment confirmed.' :
          `A$${(payment.data.amount / 100).toFixed(2)} awaiting confirmation. Check the reader before taking another payment.`}</Text>}
      </>}
    </View>
  );
}
