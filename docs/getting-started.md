# Getting started

Install the app with [Docker Compose](../README.md#quick-start) or [Helm](deployment.md), then:

1. **Sign in.** Read the master password and enter `admin` in the email field. Save the password: the file is deleted on the first sign-in. If you lose it, see [Lost master password](deployment.md#lost-master-password).

   ```sh
   # Docker Compose
   docker compose exec app /thehackerdispatch master-password

   # Kubernetes
   kubectl -n thehackerdispatch exec deployment/thehackerdispatch -- /thehackerdispatch master-password
   ```

Then go through these pages of the admin panel, in this order:

2. **settings:** decide who can have an account. By default, any valid email address can. To limit it, turn on **Only company email addresses** and list the domains, one per line. With SSO and the limit on, accounts are created at the first sign-in. With it off, SSO only lets in accounts you create in **users**. Turn on **Public board** to let anyone read the stories and threads without signing in. Also review how often sources are checked, when content expires, the daily limits, and the name and colors.
3. **sections:** keep, rename, or add sections. Each one can have its own prompt.
4. **prompt:** write the global prompt: who reads the board, what matters, what is critical, and how to write.
5. **channels** (optional): add Slack channels, then choose one on each section's page. This needs [`SLACK_BOT_TOKEN`](configuration.md), and the Slack app must be invited to each channel. To send events to your own endpoint, add one in **webhooks** ([how they work](architecture.md#webhooks)).
6. **sources:** add RSS/Atom feeds, or import [`sources.opml`](sources.opml), a catalog of 39 security feeds.
7. **llm:** add a provider and a model, press **Test**, and choose the primary model for curation. Curation is paused until you do. Writing uses the same models unless you choose others.
8. **users:** with [SSO](configuration.md#sso) and the domain limit on, people just sign in. Otherwise, add an account for each person. For password accounts, send them the temporary password. It is shown only once and expires in 72 hours. At the first sign-in, they choose their own password. To let someone post stories, tick **Can post stories** when you add the account, or later on their page. Admins can always post.

To start right away, press **Fetch all now** in **sources**. The first story can still take a few hours, because stories are spread over the day. Only critical ones go out immediately.

Meanwhile, **decisions** shows what the LLM decided about each item and why. Use it to improve the prompts.
