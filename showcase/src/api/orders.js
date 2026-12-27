export function handler(id) {
  if (!id) {
    return { status: 400, body: { error: 'missing id' } };
  }
  return { status: 200, body: { id } };
}
