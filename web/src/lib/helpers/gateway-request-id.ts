// Only gateway-generated response IDs are safe to propagate from a header
// to log search. The internal gateway_requests.id is a different identifier.
export function isGatewayRequestId(
  value: string | null | undefined
): value is string {
  return typeof value === 'string' && /^req-[a-f0-9]{32}$/.test(value)
}
