# Getting started

After installing, set up the app in the admin panel:

1. **Sign in** as `admin` with the master password. Save it: the file is deleted on the first login. If you lose it, see [Lost master password](deployment.md#lost-master-password).

   ```sh
   # Docker Compose
   docker compose exec app /thehackerdispatch master-password

   # Kubernetes
   kubectl -n thehackerdispatch exec deploy/thehackerdispatch -- /thehackerdispatch master-password
   ```

2. **Settings:** set the company email domains. Until then, only `admin` can sign in. Here you also set how often feeds are read, how long content lives, and how many posts go out per day.

3. **Sources:** add RSS/Atom feeds, or import [`sources.opml`](sources.opml), a catalog of 39 security feeds.

4. **Sections and prompt:** adjust the sections and write the global prompt: who reads the board, what matters, and how to write. Each section can have its own prompt too.

5. **LLM:** add a provider and a model, press "test", and choose the curation model. Curation stays paused until you do. For Gemini, use the type `openai-compatible` with the base URL `https://generativelanguage.googleapis.com/v1beta/openai/`.

6. **Channels** (optional): add Slack channels and choose one for each section. This needs `SLACK_BOT_TOKEN`, and the Slack app must be invited to each channel.

Once it's running, **decisions** shows what the LLM decided for each item and why. Use it to improve the prompts.
