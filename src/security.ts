import { sensitiveKeys } from './config.js';

export function redact(value: unknown): unknown {
  if (typeof value === 'string' && /[?&](?:access[_-]?token|refresh[_-]?token|token|sig|signature|x-(?:amz|goog)-(?:signature|credential))=/i.test(value)) return '[REDACTED]';
  if (Array.isArray(value)) return value.map(redact);
  if (!value || typeof value !== 'object') return value;

  return Object.fromEntries(
    Object.entries(value as Record<string, unknown>).map(([key, child]) => [
      key,
      sensitiveKeys.test(key) ? '[REDACTED]' : redact(child),
    ]),
  );
}
