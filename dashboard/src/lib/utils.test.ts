import {
  areStrArraysEqualOrdered,
  cn,
  isEmptyValue,
  isJSONString,
} from './utils';

describe('cn', () => {
  it.each(['text-xs-', 'text-sm-', 'text-sm+'])(
    'keeps %s and the text color in either order',
    (size) => {
      expect(cn(size, 'text-primary')).toBe(`${size} text-primary`);
      expect(cn('text-primary', size)).toBe(`text-primary ${size}`);
    },
  );

  it.each([
    ['text-xs', 'text-xs-'],
    ['text-xs-', 'text-xs'],
    ['text-sm', 'text-sm-'],
    ['text-sm-', 'text-sm'],
    ['text-sm', 'text-sm+'],
    ['text-sm+', 'text-sm'],
    ['rounded-md', 'rounded-sm+'],
    ['rounded-sm+', 'rounded-md'],
  ])('lets %s be overridden by %s', (initial, override) => {
    expect(cn(initial, override)).toBe(override);
  });
});

it('returns true when the value is undefined or "undefined"', () => {
  expect(isEmptyValue(undefined)).toBe(true);
  expect(isEmptyValue('undefined')).toBe(true);
});

it('returns true when the value is null or "null"', () => {
  expect(isEmptyValue(null)).toBe(true);
  expect(isEmptyValue('null')).toBe(true);
});

it('returns true when the value is an empty string', () => {
  expect(isEmptyValue('')).toBe(true);
});

it('returns true when the value is "NaN" or not a number', () => {
  expect(isEmptyValue('NaN')).toBe(true);
  expect(isEmptyValue(NaN)).toBe(true);
});

it('returns true when the value is an empty object or array', () => {
  expect(isEmptyValue({})).toBe(true);
  expect(isEmptyValue([])).toBe(true);
});

it('returns false when the value is has at least one property or the array has at least on item in it', () => {
  expect(isEmptyValue({ foo: 'Bar' })).toBe(false);
  expect(isEmptyValue(['foo', 'bar'])).toBe(false);
});

it('returns false when the value is an Error', () => {
  expect(isEmptyValue(new Error('something went wrong'))).toBe(false);
  expect(isEmptyValue(new TypeError('fetch failed'))).toBe(false);
});

it('returns false when the value is either a number or string', () => {
  expect(isEmptyValue(1234)).toBe(false);
  expect(isEmptyValue('Hello there')).toBe(false);
});

it('compares string arrays in order', () => {
  expect(
    areStrArraysEqualOrdered(
      ['tenant_id', 'order_id'],
      ['tenant_id', 'order_id'],
    ),
  ).toBe(true);
  expect(
    areStrArraysEqualOrdered(
      ['tenant_id', 'order_id'],
      ['order_id', 'tenant_id'],
    ),
  ).toBe(false);
  expect(
    areStrArraysEqualOrdered(['tenant_id'], ['tenant_id', 'order_id']),
  ).toBe(false);
});

it('returns true when the value is a valid JSON string', () => {
  expect(isJSONString('{"foo": "bar"}')).toBe(true);
});

it('returns false when the value is not a valid JSON string', () => {
  expect(isJSONString('{"foo": "bar"')).toBe(false);
});
