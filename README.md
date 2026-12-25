# Moss & Ink

A personal blog with a Go server, server-rendered article pages, and an owner-only dashboard. The name, author, introductory text, About page, and six example articles are sample content.

## Use this connected blog

Visit [the blog](http://localhost:8080) and [the dashboard](http://localhost:8080/studio). This computer runs the Go server. The current private `.env` selects Neon Postgres and Neon Auth. To restart the site when the server is stopped, run `go run .` in this folder with Go 1.27.4 or later. The browser assets are already built.

1. Sign in with the verified owner account, then choose **Dashboard** from the account menu. This Neon branch already has an owner linked by user ID. One-time setup is disabled.
2. Choose **Personalize** on the dashboard to replace the blog title, author, introduction, and About text. On a phone, tap the sliders beside **New post**.
3. Choose **New post**. Write plain paragraphs separated by blank lines or use the Markdown buttons. The topic defaults to Journal. The optional description appears on the home page. When blank, it comes from the article.
4. Add a cover, insert images in the text, or skip both. Use the description field for the cover and replace the selected placeholder after inserting an inline image. Select **Preview** to review the body and **Write** to continue.
5. Choose **Save draft** to keep a post private. **Publish** makes it visible on this instance. For a published article, **Update** changes the live article and **Unpublish** returns it to drafts. The editor warns about unsaved changes. Save before closing.
6. Open any example article under **Your posts** to edit, unpublish, or delete it. Six examples were added once on this branch to preserve the preview. Setting `SEED_POSTS=false` before the first launch of a new database starts with an empty blog.

Keep `.local` and `.env` private. Never paste the database URL into the browser or a chat. If the URL is exposed, rotate the role password through Neon, replace `DATABASE_URL` in `.env`, update any other consumers and restart the server. 

### Reading the dashboard

The top row shows lifetime post views since tracking began, registered Neon Auth accounts including the owner, published posts and current bookmarks. Choose **Post views** to compare individual articles or **New users** to see signups across the blog. **View data** opens a table. The 24-hour chart uses hours and the 7, 30 and 90-day charts use calendar days, including the current partial period. All times are UTC. Historical views remain in the overall total when a post is deleted.

A view is a successful GET for a published article. Repeat opens count. The server skips HEAD requests, prefetches and common crawler signatures. It records counts without viewer identifiers or tracking requests. The numbers are approximate because some bots resemble browsers and some clients serve cached pages.

Go combines views in memory by post and hour, saves changed counters to Neon every 30 seconds in batches of up to 200, and flushes on graceful shutdown. Retries and separate processes have independent cumulative checkpoints. A crash can lose unsaved views, normally up to 30 seconds and potentially longer during an outage. The owner dashboard checks once a minute while visible. Switching charts or filtering uses the same response. Allow about 90 seconds for a view to appear.

Public HTML is cached in each Go process for up to a minute. Edits clear that process’s cache immediately. If you deploy multiple replicas, other replicas can serve the previous version until expiry. Keep article requests routed through Go for counting. Static assets and immutable uploaded images can be served through a CDN.

### Offline development

Without a `DATABASE_URL` or `NEON_AUTH_URL`, the blog uses SQLite in `.local/blog.db`. Only in this mode does the local editor email in `.local/owner.txt` work for sign-in. The local server uses bcrypt and HTTP-only session cookies. Local accounts, bookmarks and new edits do not sync to Neon. Google sign-in is disabled in offline mode.

## Configure another Neon project

Use [Neon Console](https://console.neon.tech/) for the project. Keep the database and auth URLs on the same branch. The Go server connects directly through pgx. The Neon Data API is unnecessary.

1. Copy `.env.example` to `.env`. Set `DATABASE_URL` to the Neon connection string for a database role that can create and own the blog tables. Keep TLS enabled. See [Neon's connection guide](https://neon.com/docs/connect/connect-securely).
2. Enable [Managed Better Auth](https://neon.com/docs/auth/overview) on the branch. Under **Settings → Better Auth → Project Info**, copy the full **Auth URL**, ending in `/auth`, into `NEON_AUTH_URL`. The default signing key URL is the Auth URL followed by `/.well-known/jwks.json`. If the console gives a different JWKS URL, set `NEON_AUTH_JWKS_URL`. See [Neon's Auth configuration](https://neon.com/docs/auth/guides/manage-auth-api).
3. Enable email/password and Google as providers in Neon. For Google, configure the client and exact redirect URI shown by Neon. Keep any Google client secret in the provider settings. Add the HTTPS blog origin to the trusted domains. For local testing with Neon, enable the branch's [localhost setting](https://neon.com/docs/reference/api/auth/get-neon-auth-allow-localhost) and use `http://localhost:8080`. Configure email delivery if requiring email verification.
4. To configure the owner directly, create an account on the blog, copy your user ID from Neon’s Better Auth user list into `OWNER_ID` and restart. This explicit setting takes precedence over the registered owner in `blog_owner`. Without either, all accounts are readers. The alternative one-time setup requires the original local editor database, `HOST=127.0.0.1`, and `ENABLE_OWNER_SETUP=true`. To claim an unassigned blog during setup, sign in at `/studio` on localhost and enter the original editor password from `.local/owner.txt`. Disable setup and restart once the account is linked. The stored subject works on any server using the same branch with `OWNER_ID` left empty.
5. Open `/studio` and personalize the blog. Check an article in a signed-out browser, then sign in as a reader to test bookmarks.

With `DATABASE_URL` set, the Go server uses the pooled connection for the app and a direct Neon connection to initialize the schema. The browser uses the local build of `@neon/auth`. Go checks the short-lived JWT signature, issuer, audience, role and expiration. Sign-out ends the browser session. An issued JWT can remain valid until expiry. Hosted mode has no local password login. Customize the sample byline and About page before sharing a public link.

### Move local writing to a fresh Neon blog

Stop the local preview. Back up `.local`, configure Neon as above and run `go run . -import-local` from the project folder before personalizing the destination. Then start `go run .` normally. Import requires an empty destination blog and leaves the local files unchanged. It copies your posts, their publication states, edited examples, all uploaded images and saved personalization. Untouched sample posts, local accounts, and bookmarks stay on this computer. Anyone with the hosted site URL can read posts marked published, so review these before deploying. Remove the hosted connection settings to reopen local mode.

### Deploying

On the production host, leave `ENABLE_OWNER_SETUP` off, set `HOST` to the interface required by your host, and configure the public HTTPS origin in Neon. Replace the shared development Google credentials and shared email service with your own credentials and SMTP provider before launch. See [Neon’s production checklist](https://neon.com/docs/auth/production-checklist) and [Google OAuth setup](https://neon.com/docs/auth/guides/setup-oauth). Password recovery uses [Neon email codes](https://neon.com/docs/auth/guides/plugins/email-otp).

Run `go build -o blog .` on the target platform. Deploy the executable together with the `static`, `templates`, and `content` directories. Start in their parent directory with the Neon variables configured as server-side secrets, and route HTTPS traffic to `PORT`. Do not upload the local database, owner password, or a local `.env` file. Running on localhost does not put the blog on the internet.

Each upload can be up to 8 MB in JPEG, PNG, WebP, or GIF format. Uploads are stored as database bytes and served through a random public URL. Anyone who has a URL can view that image, even before its article is published. Images remain available after posts change or are deleted, since multiple posts can share an image. Avoid private material and strip sensitive image metadata before uploading.

## Development

- `go test ./...` covers guest access, signup, owner permissions, draft visibility, images, editing conflicts, signed test tokens, bookmarks, profile changes and import. Set `BLOG_TEST_POSTGRES` to a **throwaway direct PostgreSQL connection** to exercise the PostgreSQL path with a temporary schema. Otherwise the tests use in-memory SQLite.
- `go vet ./...` checks the Go code. Run `npm ci` and `npm run build` only when rebuilding the vendored icons, typefaces, or auth bundle. Handwritten JS and CSS live under `static/`.
- Use `/` for keyboard search and Escape to dismiss a dialog. The theme and post layout preferences stay in the browser. Animations respect the system reduced-motion setting.

## Design and credits

[Tania Rascia’s website](https://www.taniarascia.com/) informed the short introduction and dated archive. [Josh Comeau’s article listings](https://www.joshwcomeau.com/) inspired the short summaries. The blog uses locally served [Phosphor icons](https://github.com/phosphor-icons/core) and [Fontsource](https://fontsource.org/) editions of Fraunces, DM Sans, and Lora. Their licenses live beside the assets. The original landscape and three covers were made with the built-in image generation tool. [Artwork files and prompts](docs/art.md) are included.
