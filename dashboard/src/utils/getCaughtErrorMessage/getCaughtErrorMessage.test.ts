import getCaughtErrorMessage from './getCaughtErrorMessage';

it('returns the message of an error', () => {
  expect(getCaughtErrorMessage(new Error('Request failed.'), 'fallback')).toBe(
    'Request failed.',
  );
});

it('returns the message of a thrown object with a message', () => {
  expect(
    getCaughtErrorMessage({ message: 'Request failed.' }, 'fallback'),
  ).toBe('Request failed.');
});

it('returns the fallback when there is no message', () => {
  expect(getCaughtErrorMessage(new Error(''), 'fallback')).toBe('fallback');
  expect(getCaughtErrorMessage({ message: 42 }, 'fallback')).toBe('fallback');
  expect(getCaughtErrorMessage('Request failed.', 'fallback')).toBe('fallback');
  expect(getCaughtErrorMessage(null, 'fallback')).toBe('fallback');
  expect(getCaughtErrorMessage(undefined, 'fallback')).toBe('fallback');
});
