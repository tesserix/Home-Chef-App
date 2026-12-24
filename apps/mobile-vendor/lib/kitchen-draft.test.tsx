import React from 'react';
import { jest, it, expect } from '@jest/globals';
import { act, create } from 'react-test-renderer';
import { OnboardingHelp } from '../../../packages/chef-assist/OnboardingHelp';

jest.mock('react-native', () => ({
  Text: 'Text', View: 'View', Pressable: 'Pressable',
  Keyboard: { dismiss: jest.fn() }, StyleSheet: { create: (x: unknown) => x },
}));

it('responds to an empty tap and keeps the suggested text pending until accepted', async () => {
  (globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const description = 'I cook South Indian meals in my home kitchen for you to enjoy.';
  const request = jest.fn(async () => ({ description, tags: ['Dosa'] }));
  const apply = jest.fn();
  const render = (cuisines: string[]) => (
    <OnboardingHelp label="Draft with AI" input={{ vertical: 'kitchen', cuisines }}
      request={request} apply={apply} />
  );
  let screen!: ReturnType<typeof create>;
  await act(async () => { screen = create(render([])); });
  const action = (label: string) => screen.root.findAllByType('Pressable' as never)
    .find((node) => node.findByType('Text' as never).props.children === label)!;
  try {
    expect(action('Draft with AI').props.disabled).toBe(false);
    await act(async () => { await action('Draft with AI').props.onPress(); });
    expect(JSON.stringify(screen.toJSON())).toContain('Select a cuisine above');
    expect(request).not.toHaveBeenCalled();
    await act(async () => screen.update(render(['South Indian'])));
    await act(async () => { await action('Draft with AI').props.onPress(); });
    expect(request).toHaveBeenCalledTimes(1);
    expect(JSON.stringify(screen.toJSON())).toContain(description);
    expect(apply).not.toHaveBeenCalled();
    await act(async () => { action('Use draft').props.onPress(); });
    expect(apply).toHaveBeenCalledWith(description);
  } finally {
    await act(async () => screen.unmount());
  }
});
