import type { APIRoute } from "astro";
import { docsOrigin } from "./settings";

// Only accept events for this property from the production site.
export const POST: APIRoute = async ({ request, url }) => {
  if (url.origin !== docsOrigin || request.headers.get("origin") !== docsOrigin) {
    return new Response(null, { status: 403 });
  }

  // The tracker sends a small, fixed-length JSON string as text/plain.
  const length = Number(request.headers.get("content-length"));
  if (!length) return new Response(null, { status: 400 });
  if (length > 16_384) return new Response(null, { status: 413 });

  const event = await request.json().catch(() => null);
  if (
    event?.d !== url.hostname ||
    typeof event.u !== "string" ||
    URL.parse(event.u)?.origin !== docsOrigin
  ) {
    return new Response(null, { status: 400 });
  }

  // Trust only Cloudflare's visitor IP. Never forward cookies, credentials
  // or client-supplied forwarding headers.
  const headers = new Headers({ "content-type": "text/plain" });
  const ip = request.headers.get("cf-connecting-ip");
  if (ip) headers.set("x-forwarded-for", ip);
  const agent = request.headers.get("user-agent");
  if (agent) headers.set("user-agent", agent);

  const upstream = await fetch("https://plausible.io/api/event", {
    method: "POST",
    headers,
    body: JSON.stringify(event),
    redirect: "manual",
  });
  const status = upstream.status;
  return new Response(null, { status: status >= 300 && status < 400 ? 502 : status });
};
