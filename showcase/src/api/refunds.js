export function handler(id) {
  if (typeof id === 'string') id = id.trim();
  if (!id) {
    return { status: 400, body: { error: { code: 'MISSING_ID', message: 'missing id' } } };
  }
  return { status: 200, body: { id } };
}
