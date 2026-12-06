# Deployment Guide

Zero-bloat deployment steps for **OpenCode Cloud** (`hf-space/`, `cf-worker/`, `cf-pages/`).

---

## 1. Generate Google Drive `rclone` Token (Optional, for State Persistence)

Run on a machine with a browser:

```bash
rclone authorize "drive"
```

Copy the printed JSON token (`{"access_token":...,"expiry":"..."}`) — you will paste it as `RCLONE_CONFIG_GDRIVE_TOKEN` in your Hugging Face Space secrets.

---

## 2. Deploy `hf-space/` to Private Hugging Face Space

1. Create a **Private** Hugging Face Space with SDK **Gradio** (`CPU basic · 2 vCPU · 16 GB`).
2. In **Space Settings → Variables and secrets**, add:
   - `GITHUB_TOKEN` *(Secret)*: GitHub PAT for cloning/pushing repos.
   - `RCLONE_CONFIG_GDRIVE_TOKEN` *(Secret)*: JSON token from Step 1.
   - `INTERNAL_PROXY_SECRET` *(Secret)*: Random secret string (generate with `openssl rand -hex 32`).
   - `GIT_USER_NAME` / `GIT_USER_EMAIL` *(Variables, optional)*: Git commit identity.
3. Push only `hf-space/` to your Space repo:

**Option A — From the root repo using `git subtree`:**

```bash
git remote add hf https://huggingface.co/spaces/<YOUR_HF_USER>/<YOUR_SPACE_NAME>
git subtree push --prefix hf-space hf main
```

**Option B — Standalone git repo inside `hf-space/`:**

```bash
cd hf-space
git init -b main
git remote add origin https://huggingface.co/spaces/<YOUR_HF_USER>/<YOUR_SPACE_NAME>
git add .
git commit -m "Initial OpenCode Space"
git push -u origin main
```

Wait until the Space status shows **Running**.

---

## 3. Deploy `cf-worker/` (Cloudflare Worker Tunnel)

1. Update `HF_SPACE_URL` (and optionally `ALLOWED_ORIGIN` to your Pages URL) in `cf-worker/wrangler.jsonc`.
2. Authenticate Wrangler (if not already logged in) and set the 4 required secrets:

```bash
cd cf-worker
npx wrangler login

npx wrangler secret put HF_TOKEN
npx wrangler secret put INTERNAL_PROXY_SECRET
npx wrangler secret put ACCESS_PASSWORD
npx wrangler secret put SESSION_SECRET

npm run deploy
```

Note the deployed Worker URL (e.g., `https://opencode-hf-tunnel.<subdomain>.workers.dev`).

---

## 4. Deploy `cf-pages/` (Control Dashboard)

Reuse the Wrangler binary already installed in `cf-worker/node_modules` (no extra installs):

```bash
npx --prefix cf-worker wrangler pages deploy cf-pages --project-name=opencode-control --branch=main
```

Open the resulting Pages URL on your phone, tap **Settings**, and enter your **Worker URL** and **ACCESS_PASSWORD**.

---

## 5. Run End-to-End Smoke Test

From the repo root:

```bash
./scripts/smoke_test.sh https://opencode-hf-tunnel.<subdomain>.workers.dev <YOUR_ACCESS_PASSWORD>
```
