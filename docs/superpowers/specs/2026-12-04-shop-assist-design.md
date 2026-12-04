# Shop Assist first release

## Product scope

Shop Assist launches with a public landing page and PC assembly as its first vertical. A visitor can browse a small curated component catalog and assemble a draft before creating an account. Signed-in users can name, save, reopen, edit and delete builds from their profile. A saved build is private to its owner. The first release uses a Persian right-to-left interface.

Each selected part accepts an optional manual price in whole tomans, including zero. The server validates price bounds and calculates the total of entered prices. The interface shows how many selected parts still need a price and the last manual update for each priced component. Changing a selected part clears the previous part's price. Each build has at most one selection per supported category. CPU, motherboard, memory, graphics, storage, power supply and case cover the initial flow. The catalog is shipped as a versioned seed. Record the exact model and a manufacturer specification URL with each versioned catalog entry. Use stable IDs so seed updates preserve saved builds. Prepare the initial catalog from verified manufacturer specifications. Compatibility checks use stored fields at runtime.

Users can also add a custom part by entering its name and category, with optional compatibility specifications and the same manual price as a catalog part. Keep custom parts inside their respective builds. Use the same normalized fields for both sources and attribute user-entered specifications in the interface.

Compatibility starts with CPU socket and motherboard memory generation. The app shows mismatches as warnings and reports when it has insufficient data. These checks cover only the supported rules.

## Visual and interaction design

Design a responsive Persian RTL experience with a distinctive identity rooted in PC hardware. Use a dark graphite palette, bright teal accents, high-contrast Persian type and original hardware imagery. On the landing page, pair a rendered PC with a direct route into the builder. Give the builder clear component cards, concise spec labels, a visible running total and an at-a-glance compatibility summary. On narrow screens, use a single-column flow with a compact total summary that leaves room for content and navigation. Keep the profile and account forms visually consistent with the landing page.

Use restrained hover and focus transitions, short state-change animations and lightweight imagery. Respect reduced-motion preferences. Provide keyboard navigation, visible focus, and clear empty, loading, error and success states. Verify the landing, builder, registration, and profile at representative mobile, tablet and desktop widths. Keep separate layout and interaction checks for Persian text, mixed-direction component names, digits and prices.

## Architecture and decision

The selected approach is a monorepo with a React and TypeScript frontend and Go API. A multi-stage root Dockerfile builds the React assets, embeds them in the Go binary and produces one runtime image. Go serves the assets, client-side routes, the API under /api and health endpoints. Frontend and API launch together on a single HTTPS origin. Unmatched API and static asset requests return appropriate errors independently of client-side routing.

Independent frontend and API hosting would allow separate releases and scaling. The selected single-image deployment fits the requested single release and keeps public routing and session configuration together. PostgreSQL runs separately, with persistent storage. The proposed deployment baseline is Docker Compose on one Linux server behind a TLS reverse proxy, with the option to provide a separately managed PostgreSQL instance.

## Accounts and data

Use passwordless accounts and opaque server-side sessions stored in PostgreSQL. Public registration and returning-user sign-in use the same flow. Normalize Iranian mobile numbers to E.164, accept Persian and Arabic digits, and enforce database uniqueness on the normalized number. Verify the number with a short-lived, single-use OTP before creating an account or authenticated session. Bind each challenge to its number, store a keyed digest rather than a plaintext code, and enforce attempt limits, request rate limits and resend cooldowns. Responses before verification should avoid account enumeration. Use secure, HTTP-only cookies in production, revoke sessions at logout, and require same-origin checks for browser mutations.

Production requires a configured SMS provider for Iranian mobile numbers. Keep delivery behind a small provider interface and define the concrete adapter when provider documentation is available. Production startup rejects missing delivery configuration and any code exposure setting. For isolated staging or local development, an explicit server-side setting can return the OTP in the initiating API response and show it on the verification screen. Restrict access to staging and give it separate credentials and data. A staging instance that exposes codes cannot establish control of a real phone number. Keep OTPs and full phone numbers out of logs, URLs and production diagnostics. Test that production rejects the staging exposure setting and that production responses never contain codes. Verify real SMS delivery before launching publicly.

Enforce ownership in all build reads and writes. Keep schema migrations versioned and run them as an explicit release step. Use transactions where updates affect both a build and its selections, and test that concurrent updates cannot leave a partial build.

## Release and operation

- Include a root Dockerfile, Compose configuration, a non-secret environment template and docs for local development and server deployment.
- Document the database connection, public origin, listen address, production cookie settings, SMS provider credentials and the staging-only OTP exposure setting. Separate build-time settings from runtime configuration. Keep real deployment values in server-side configuration.
- Run the container as a non-root user. Handle graceful shutdown, database connectivity readiness and liveness. Keep verification codes, session identifiers and database connection strings out of application logs.
- Verify API and frontend tests, typed frontend build, migrations against PostgreSQL, container startup and an end-to-end registration, returning-user sign-in and build flow. Include an ownership check with a second account.
- Document TLS, deployment, backup and restore, health checks and rollback. Treat production readiness as verified for the target deployment after these checks run with the actual production configuration.
- The user handles production deployment after the repository is pushed.

## Later releases

Evaluate whether a suitable Digikala MCP server exists and can be deployed with approved credentials and terms. Verify the capability to match products and read prices before scheduling automatic refresh. Add external quotes with source, currency and retrieval time while preserving manual prices. Keep Digikala access and MCP outside the first release's runtime dependencies.
