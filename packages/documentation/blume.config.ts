import { defineConfig } from "blume";
import { cloudflare } from "blume/deploy";
import { filesystem, githubReleases } from "blume/sources";
import { docsOrigin, eventPath } from "./analytics/settings";

// The public origin of the docs site. SITE_URL overrides it, for example to build
// a copy for another host.
const site = process.env.SITE_URL || docsOrigin;

export default defineConfig({
  title: "wp-ssh-bridge",
  description:
    "Refresh local WordPress sites over SSH, deploy to staging, or migrate between hosts. Pseudonymize personal data during a pull or on an existing development copy.",
  logo: { image: "/logo.svg", text: "wp-ssh-bridge" },

  content: {
    sources: [
      // Hand-written docs. The prefix mounts them under /docs so the site root
      // stays free for the landing page in pages/index.astro.
      // The MDX pages live at the repository root, outside this package, so the
      // content and the site that renders it stay separable.
      filesystem({ root: "../../docs", prefix: "docs" }),
      // Every GitHub release becomes a changelog entry. Blume renders the
      // timeline at /changelog and a feed at /changelog/rss.xml. Builds pass
      // GITHUB_TOKEN so the API rate limit does not empty the changelog.
      githubReleases({
        prefix: "changelog",
        owner: "Citation-Media",
        repo: "wp-ssh-bridge",
      }),
    ],
  },

  theme: {
    accent: "#0f8a6a",
    radius: "md",
    mode: "system",
    fonts: {
      display: "inter-tight",
      body: "inter",
      mono: "jetbrains-mono",
    },
  },

  navigation: {
    tabs: [
      { label: "Docs", path: "/docs", icon: "book-open" },
      // The timeline is generated, not a content page, so the tab needs an
      // explicit href or it would land on the newest release instead.
      { label: "Changelog", path: "/changelog", href: "/changelog", icon: "history" },
    ],
    cta: { href: "/docs/installation", label: "Install" },
    repo: "https://github.com/Citation-Media/wp-ssh-bridge",
  },

  footer: {
    links: [
      { label: "Citation Media", href: "https://citation.media/en/" },
      { label: "Imprint", href: "https://citation.media/en/imprint/" },
      { label: "Privacy Policy", href: "https://citation.media/en/privacy-policy/" },
    ],
  },

  // "Last updated" from git history. CI checks out with fetch-depth: 0 so the
  // dates are real; release-sourced changelog pages carry their own date.
  lastModified: "git",
  dateFormat: { dateStyle: "medium" },

  markdown: {
    imageZoom: true,
    code: { icons: true, wrap: false },
  },

  agents: {
    llmsTxt: {
      enabled: true,
      details: [
        "## When to use wp-ssh-bridge",
        "",
        "Use pull to refresh a DDEV, wp-env, or standalone project. Personal data is pseudonymized by default. Use push to send changes to staging, or clone on a destination host to migrate a site with its original data. Use pseudonymize on a development database that has already been imported.",
        "",
        `Install the latest release with \`curl -fsSL ${site}/install.sh | sh\`, then run \`wp-ssh-bridge init\` in the project and \`wp-ssh-bridge pull --silent\`. Use \`wp-ssh-bridge config schema\` to discover settings. For an existing development copy, \`wp-ssh-bridge pseudonymize\` previews a local rewrite. Verify the database and back it up before applying.`,
      ].join("\n"),
    },
    // Publishing the project's agent skill here makes it installable without
    // Git: the build bundles each skill directory and serves it under
    // /.well-known/agent-skills/ per the Agent Skills Discovery RFC.
    skills: "../../skills",
    // Hosted MCP server for coding agents (Claude Code, Cursor, VS Code).
    // Needs server output, configured under deployment below.
    mcp: {
      enabled: true,
      route: "/mcp",
      name: "wp-ssh-bridge docs",
      instructions:
        "Documentation for the wp-ssh-bridge CLI, which transfers WordPress sites over SSH and pseudonymizes development databases. Use search_docs to find the command page (pull, push, clone, pseudonymize) or the configuration reference before answering questions about flags, config keys, environment variables, or DDEV and wp-env behaviour.",
    },
  },

  seo: {
    og: { enabled: true },
    rss: { enabled: true, types: ["changelog"] },
    sitemap: true,
    robots: true,
    structuredData: true,
    organization: {
      name: "Citation Media",
      sameAs: ["https://github.com/Citation-Media"],
    },
    software: {
      operatingSystem: "macOS, Linux",
      price: 0,
    },
  },

  // Bundle the npm tracker once for all pages, including the custom homepage.
  // Astro's page scripts persist across Blume's client-side navigations.
  integrations: [
    {
      name: "docs-plausible",
      hooks: {
        "astro:config:setup"({ injectRoute, injectScript }) {
          injectScript("page", `
            import { init as initPlausible } from "@plausible-analytics/tracker";
            if (location.origin === ${JSON.stringify(docsOrigin)}) {
              initPlausible({ domain: location.hostname, endpoint: ${JSON.stringify(eventPath)} });
            }
          `);
          injectRoute({
            pattern: eventPath,
            entrypoint: new URL("./analytics/event.ts", import.meta.url),
            prerender: false,
          });
        },
      },
    },
  ],

  // The Worker handles MCP, Plausible events and content negotiation.
  deployment: cloudflare({ output: "server", site }),
});
