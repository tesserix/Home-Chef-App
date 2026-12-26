import React from 'react';
import { jest, it, expect } from '@jest/globals';
import { act, create } from 'react-test-renderer';
import { KitchenTeam } from '../components/KitchenTeam';
import { api } from './api';

jest.mock('react-native', () => ({
  Text:'Text', View:'View', Pressable:'Pressable', Modal:'Modal', ScrollView:'ScrollView',
  TextInput:'TextInput', StyleSheet:{create:(styles:unknown)=>styles},
}));
jest.mock('@homechef/mobile-shared/ui', () => ({KeyboardAwareScrollView:'ScrollView'}));
jest.mock('react-native-safe-area-context', () => ({SafeAreaView:'SafeAreaView'}));
jest.mock('expo-router', () => ({router:{replace:jest.fn()}}));
jest.mock('../store/kitchen', () => ({useKitchen:()=>undefined}));
jest.mock('../store/auth-store', () => ({useAuthStore:{}}));
jest.mock('./api', () => ({api:{post:jest.fn(async()=>({data:{}}))}}));
jest.mock('@tanstack/react-query', () => ({
  useQueryClient:()=>({}),
  useQuery:()=>({
    data:{kitchens:[{id:'a',name:'Olive',primary:true,role:'owner'}],members:[{id:'primary',role:'owner',primary:true,self:true,email:'owner@example.org'}],invites:Array.from({length:5},(_,i)=>({id:String(i),role:'owner',email:i+'@example.org',expiresAt:'2099-01-01T00:00:00Z'}))},
    refetch:async()=>({}),
  }),
}));

it('invites a limited chef by default for the displayed kitchen', async () => {
  (globalThis as typeof globalThis & {IS_REACT_ACT_ENVIRONMENT:boolean}).IS_REACT_ACT_ENVIRONMENT=true;
  let screen!:ReturnType<typeof create>;
  await act(async()=>{screen=create(<KitchenTeam />);});
  try {
    const buttons=()=>screen.root.findAllByType('Pressable' as never);
    await act(async()=>{buttons()[0]!.props.onPress();});
    await act(async()=>screen.root.findByProps({accessibilityLabel:'Email address'}).props.onChangeText('team@example.org'));
    expect(screen.root.findByProps({accessibilityLabel:"Co-owner"}).props.disabled).toBe(true);
    expect(JSON.stringify(screen.toJSON())).toContain("5 of 5");
    const send=buttons().find(node=>node.findByType('Text' as never).props.children==='Send invitation');
    await act(async()=>{send!.props.onPress();});
    expect(api.post).toHaveBeenCalledWith('/chef/team',{action:'invite',role:'chef',email:'team@example.org',kitchenId:'a'});
    expect(JSON.stringify(screen.toJSON())).toContain('Invitation sent');
  } finally {
    await act(async()=>screen.unmount());
  }
});
