/**
 * Lightsoft fork (LIGH-834): credentials for an access proxy in front of the
 * server (Cloudflare Access service token), so the app works off the tailnet.
 *
 * The public hostname only lets a request through to the server when it
 * carries these two headers; signing in to the app is still required after
 * that. Both values are inlined at build time from the environment and are
 * never committed; a build without them sends nothing extra. The proxy also
 * answers with a session cookie, which the native image loaders pick up from
 * the shared cookie store, so only requests made from JS and from the
 * Shortcuts action need the headers set explicitly.
 */
const id = process.env.EXPO_PUBLIC_CF_ACCESS_CLIENT_ID;
const secret = process.env.EXPO_PUBLIC_CF_ACCESS_CLIENT_SECRET;

export const EDGE_ACCESS_HEADERS: Readonly<Record<string, string>> =
  id && secret
    ? { "CF-Access-Client-Id": id, "CF-Access-Client-Secret": secret }
    : {};
