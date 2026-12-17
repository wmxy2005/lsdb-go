function normalizeOutput(text: string) {
  return text.replace(/\r\n?/g, '\n').trim();
}

export function getHistoryOutput(
  output: string | undefined,
  message: string,
  status: 'ok' | 'error',
): string {
  if (output !== undefined) return output;
  // With no separate output, a generic success message is only a status marker.
  return status === 'ok' && normalizeOutput(message) === 'Command complete' ? '' : message;
}

// Legacy results may contain a shortened prefix of output as their message.
// Compare without changing the actual output or removing repeated script logs.
export function getHistoryMessageToAppend(
  output: string | undefined,
  message: string,
  status: 'ok' | 'error',
): string | undefined {
  const summary = normalizeOutput(message);
  if (output === undefined || !summary || (status === 'ok' && summary === 'Command complete')) {
    return undefined;
  }
  const normalizedOutput = normalizeOutput(output);
  if (normalizedOutput.includes(summary)) return undefined;
  if (summary.endsWith('…')) {
    const prefix = summary.slice(0, -1).trimEnd();
    if (prefix && normalizedOutput.startsWith(prefix)) return undefined;
  }
  return message;
}
