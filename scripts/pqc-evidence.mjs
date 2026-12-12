// Advisory assessment of trusted observations; not a TLS client or attestation verifier.
const profiles = new Set(['compatible', 'hybrid-required', 'pq-authenticated']);
const hybrid = new Set(['X25519MLKEM768', 'SecP256r1MLKEM768', 'SecP384r1MLKEM1024']);
const classical = new Set(['X25519', 'X448', 'secp256r1', 'secp384r1', 'secp521r1', 'P-256', 'P-384', 'P-521', 'prime256v1']);
const sha = /^[0-9a-f]{40}$/;
const candidate = /(?:crypto|pqc|post[-_ ]?quantum|tls|keyring|key[-_ ]?rotation|kms|signatur|attestat|backup[-_ ]?manifest|security[-_ ]?policy|certificate|key[-_ ]?exchange)/i;
const manifests = new Set(['Cargo.toml', 'Cargo.lock', 'go.mod', 'go.sum', 'package.json', 'pnpm-lock.yaml', 'package-lock.json', 'yarn.lock', 'pyproject.toml', 'uv.lock', 'requirements.txt']);

export function evaluateTransport(observation, profile) {
  if (!profiles.has(profile)) throw new Error('Unknown transport profile');
  const keyExchange = hybrid.has(observation?.group) ? 'hybrid' : classical.has(observation?.group) ? 'classical' : 'unknown';
  const result = (decision, reason) => ({decision, reason, keyExchange, pqAuthentication: 'unverified'});
  if (!observation || observation.certificateVerified !== true || observation.protocol !== 'TLSv1.3' || keyExchange === 'unknown') {
    return result('unverified', 'Missing verified TLS 1.3 negotiation evidence');
  }
  if (profile === 'pq-authenticated') {
    return result('unverified', 'PQ authentication verifier not implemented');
  }
  if (profile === 'hybrid-required' && keyExchange !== 'hybrid') {
    return result('fail', 'Classical fallback violates hybrid policy');
  }
  return result('pass', keyExchange === 'hybrid' ? 'Verified hybrid key exchange observed' : 'Compatible classical fallback observed');
}

export function inventoryTree(input) {
  if (!input || typeof input.sha !== 'string' || !sha.test(input.sha) || input.truncated !== false || !Array.isArray(input.tree)) {
    throw new Error('Complete pinned Git tree required');
  }
  const candidates = [];
  const seen = new Set();
  for (const item of input.tree) {
    if (!item || typeof item.path !== 'string' || !item.path || seen.has(item.path) ||
        !['tree','blob','commit'].includes(item.type) || typeof item.sha !== 'string' || !sha.test(item.sha)) {
      throw new Error('Invalid or duplicate Git tree entry');
    }
    seen.add(item.path);
    if (item.type !== 'blob') continue;
    const basename = item.path.split('/').at(-1);
    if (manifests.has(basename) || candidate.test(item.path)) candidates.push({path:item.path, blobSha:item.sha});
  }
  candidates.sort((a,b) => a.path < b.path ? -1 : a.path > b.path ? 1 : 0);
  return {status:'candidate-only', treeSha:input.sha, candidates};
}
