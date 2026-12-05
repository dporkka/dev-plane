// Reference policy for trusted server-side evidence only.
// Never call with request JSON, unverified JWT claims, or cached membership.
const identifier = (s) => typeof s === "string" && /^[!-~]{1,256}$/.test(s) && !/[\r\n]/.test(s);
const timestamp = (n) => Number.isSafeInteger(n) && n > 0 && n <= 253402300799;
export function resolvePrincipal(input) {
  const { policy:p, identity:i, session:s, membership:m } = input ?? {};
  if (!p || !i || !s || !m) return null;
  if (![p.issuer,p.audience,p.tenant,i.subject,s.id].every(identifier)) return null;
  if (i.kind !== "human" || i.issuer !== p.issuer || i.audience !== p.audience) return null;
  if (s.active !== true || s.issuer !== i.issuer || s.audience !== i.audience || s.subject !== i.subject ||
      ![p.now,s.issued,s.expires].every(timestamp) || s.issued > p.now || s.expires <= p.now) return null;
  if (m.active !== true || m.issuer !== i.issuer || m.subject !== i.subject || m.tenant !== p.tenant) return null;
  return Object.freeze({issuer:i.issuer,subject:i.subject,tenant:p.tenant,sessionId:s.id});
}
