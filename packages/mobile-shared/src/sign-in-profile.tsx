import React, { useEffect, useState } from 'react';
import { Image, Text, View } from 'react-native';

type Profile = {
  userId: string;
  firstName: string;
  lastName: string;
  email: string;
  emailVerified: boolean;
  avatar?: string;
  phone?: string;
};
type Client = { get(path: string): Promise<{ data: Profile }> };

export function useSignInProfile(client: Client, prefix = '') {
  const [profile, setProfile] = useState<Profile>();
  useEffect(() => {
    let active = true;
    client
      .get(prefix + '/account/sign-in-profile')
      .then(({ data }) => {
        if (active && data?.userId) setProfile(data);
      })
      .catch(() => {
        /* Keep manual entry available when offline. */
      });
    return () => {
      active = false;
    };
  }, [client, prefix]);
  return profile;
}

export function ProfilePhoto({
  uri,
  size = 44,
  children,
}: {
  uri?: string;
  size?: number;
  children?: React.ReactNode;
}) {
  const [failed, setFailed] = useState<string>();
  if (!uri?.startsWith('https://') || failed === uri) return <>{children}</>;
  return (
    <Image
      accessibilityLabel="Profile photo"
      source={{ uri }}
      onError={() => setFailed(uri)}
      style={{ width: size, height: size, borderRadius: size / 2 }}
    />
  );
}

export function SignInSummary({ profile }: { profile?: Profile }) {
  if (!profile?.email) return null;
  const name = [profile.firstName, profile.lastName].filter(Boolean).join(' ');
  return (
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12, marginVertical: 16 }}>
      <ProfilePhoto uri={profile.avatar} />
      <View style={{ flex: 1 }}>
        {name ? (
          <Text style={{ fontSize: 16, fontWeight: '600', color: '#222' }}>{name}</Text>
        ) : null}
        <Text selectable style={{ fontSize: 14, color: '#555' }}>
          {profile.email}
        </Text>
      </View>
    </View>
  );
}
