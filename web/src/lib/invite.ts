/**
 * Helpers for validating and extracting SyncorX invite tokens or 6-char room codes.
 */
const INVITE_TOKEN_RE = /^[A-Za-z0-9_-]{16,64}$/;

export function isShortRoomCode(raw: string): boolean {
  const trimmed = raw.trim();
  if (!trimmed || trimmed.includes('://') || trimmed.includes('?i=')) return false;
  const cleaned = trimmed.toUpperCase().replace(/[^A-Z0-9]/g, '');
  return cleaned.length === 6 && /^[A-Z0-9- ]+$/.test(trimmed.toUpperCase());
}

export function extractInviteToken(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return '';
  try {
    const u = new URL(trimmed);
    const tok = u.searchParams.get('i');
    if (tok) return tok.trim();
    return '';
  } catch {
    return trimmed;
  }
}

export function isValidInviteToken(token: string): boolean {
  return INVITE_TOKEN_RE.test(token.trim());
}

export function isValidJoinInput(raw: string): boolean {
  if (isShortRoomCode(raw)) return true;
  const tok = extractInviteToken(raw);
  return isValidInviteToken(tok);
}
