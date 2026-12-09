import { expect, test } from './fixtures.js';
import { redact } from '../src/security.js';

test('redacts secrets recursively', () => {
  expect(redact({ email: 'a@example.com', password: 'secret', nested: { token: 'jwt' } })).toEqual({
    email: 'a@example.com',
    password: '[REDACTED]',
    nested: { token: '[REDACTED]' },
  });
});

test('redacts string values that carry signed URL parameters', () => {
  expect(redact('https://api.siys.net/api/file?name=test&X-Amz-Signature=signed-secret')).toBe('[REDACTED]');
  expect(redact('https://api.siys.net/api/file?name=test')).toBe('https://api.siys.net/api/file?name=test');
});
