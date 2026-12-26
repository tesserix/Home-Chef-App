import { describe, it, expect } from '@jest/globals';
import {
  getStepLabels,
  getStepIndex,
  getStatusLine,
  getChipLabel,
  isPickupFulfillment,
  getEtaLine,
} from './orderSteps';

describe('orderSteps', () => {
  describe('getStepLabels', () => {
    it('uses delivery steps for delivery / chef_delivery / undefined', () => {
      const expected = ['Confirmed', 'Preparing', 'On the way', 'Delivered'];
      expect(getStepLabels('delivery')).toEqual(expected);
      expect(getStepLabels('chef_delivery')).toEqual(expected);
      expect(getStepLabels(undefined)).toEqual(expected);
    });

    it('uses pickup steps for pickup', () => {
      expect(getStepLabels('pickup')).toEqual([
        'Confirmed',
        'Preparing',
        'Ready for pickup',
        'Collected',
      ]);
    });
  });

  describe('getStepIndex', () => {
    it('keeps delivery at "Preparing" (step 1) when the food is ready', () => {
      expect(getStepIndex('ready', 'delivery')).toBe(1);
    });

    it('advances pickup to "Ready for pickup" (step 2) when ready', () => {
      expect(getStepIndex('ready', 'pickup')).toBe(2);
    });

    it('maps the terminal status to the last step for both modes', () => {
      expect(getStepIndex('delivered', 'delivery')).toBe(3);
      expect(getStepIndex('delivered', 'pickup')).toBe(3);
    });

    it('returns -1 for pre-confirm / terminal-cancelled statuses', () => {
      expect(getStepIndex('pending', 'pickup')).toBe(-1);
      expect(getStepIndex('cancelled', 'delivery')).toBe(-1);
    });
  });

  describe('getStatusLine', () => {
    it('never mentions a driver for pickup', () => {
      expect(getStatusLine('ready', 'pickup')).toBe(
        'Ready for pickup — collect from the chef',
      );
      expect(getStatusLine('delivered', 'pickup')).toBe('Collected');
    });

    it('uses delivery wording for delivery', () => {
      expect(getStatusLine('ready', 'delivery')).toBe(
        'Almost ready — heading your way soon',
      );
      expect(getStatusLine('delivered', 'delivery')).toBe('Delivered');
    });
  });

  describe('getChipLabel', () => {
    it('relabels the terminal status as Collected for pickup', () => {
      expect(getChipLabel('delivered', 'pickup')).toBe('Collected');
      expect(getChipLabel('delivered', 'delivery')).toBe('Delivered');
    });
  });

  describe('getEtaLine', () => {
    it('never promises a delivery on a pickup order', () => {
      expect(getEtaLine('pickup')).not.toMatch(/deliver/i);
      expect(getEtaLine('pickup')).toMatch(/pickup|collect/i);
    });

    it('gives a delivery estimate for delivery and chef_delivery', () => {
      expect(getEtaLine('delivery')).toMatch(/delivery/i);
      expect(getEtaLine('chef_delivery')).toMatch(/delivery/i);
    });

    it('falls back to the delivery wording when unset', () => {
      expect(getEtaLine(undefined)).toMatch(/delivery/i);
    });
  });

  describe('isPickupFulfillment', () => {
    it('is true only for pickup', () => {
      expect(isPickupFulfillment('pickup')).toBe(true);
      expect(isPickupFulfillment('delivery')).toBe(false);
      expect(isPickupFulfillment(undefined)).toBe(false);
    });
  });
});

it('honours kitchen preparation time and explicit windows', () => {
  expect(getEtaLine('pickup', '60 min')).toContain('60 min');
  expect(getEtaLine('delivery', '60 min', 'Mon 20:00–21:00')).toContain('Mon 20:00–21:00');
  expect(getEtaLine('delivery')).not.toMatch(/\d/);
});
