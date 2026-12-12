import type { TFunction } from 'i18next';

// Stable backend error strings (service-layer `var` errors in
// backend/internal/service) mapped to i18n keys, so auth failures surface in
// the user's language instead of the raw English message from the server.
const BACKEND_ERROR_KEYS: Record<string, string> = {
  'invalid username or password': 'auth.errInvalidCredentials',
  'username already exists': 'auth.errUsernameTaken',
  'username and password length >= 6 are required': 'auth.errInvalidInput',
  'current password is incorrect': 'auth.errWrongPassword',
  'item name is required': 'edit.rename.nameRequired',
  'item source folder does not exist': 'edit.rename.sourceMissing',
  'item target folder already exists': 'edit.rename.targetExists',
  'reference item not found': 'edit.reference.notFound',
  'cannot reference the current item': 'edit.reference.selfTarget',
  'reference_id must be a positive integer or null': 'edit.reference.invalid',
  'matchfolders must be an array of safe relative folder paths': 'edit.matchFolders.invalid',
  'api unreachable': 'toast.apiUnreachable',
  'invalid match request': 'matchSettings.invalid',
  'match data changed; refresh and try again': 'matchSettings.changed',
  'this item already has the folder association': 'matchSettings.conflict',
  'matched item does not exist': 'matchSettings.missingItem',
  'matched folder is unavailable': 'matchSettings.folderUnavailable',
};

// Localizes a backend error message: returns the translation for a known
// message, the raw message when it is present but unrecognized, or the
// fallback key's translation when no message was provided.
export function apiErrorMessage(t: TFunction, message: string | undefined, fallbackKey: string): string {
  if (!message) return t(fallbackKey);
  const key = BACKEND_ERROR_KEYS[message.trim().toLowerCase()];
  return key ? t(key) : message;
}
