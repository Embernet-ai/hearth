# Hearth interface (ui)

Astro and Svelte, built to static files that the Go binary embeds (see ../docs/next-interface.md).

    npm ci
    npm run build      # type check, svelte-check with no warnings, astro build to dist/
    npm test           # the ported template functions against Go's answers, and the views against the server's page data
    npm run build:ssr  # the interface drawn on the server, for the acceptance suite: dist-ssr/render.mjs

To try it in the binary: copy `dist/*` into `../internal/web/next/dist/`, build `cmd/hearth`, and open it.
The design tokens in `src/vendor/ember-ui/` are a vendored copy of `Fireball-Red-Team/embernet-ui` (version and commit in `VENDORED_FROM`) so a build
needs no credential. Never edit them here: CI runs `node src/vendor/ember-ui/verify.mjs`, which fails on any change. To refresh, run
`node <embernet-ui>/scripts/vendor.mjs ui/src/vendor/ember-ui --only=tokens` from a checkout of the tagged release.
