/**
 * EzPanel Google Drive OAuth 2.0 Stateless Relay (Cloudflare Worker)
 *
 * 环境变量（通过 `wrangler secret put` 配置）：
 * - GOOGLE_CLIENT_ID:     Google Cloud OAuth 2.0 Web Client ID
 * - GOOGLE_CLIENT_SECRET: Google Cloud OAuth 2.0 Web Client Secret
 * - RELAY_TICKET_SECRET:  任意 32+ 字节随机字符串，用于 AES-256-GCM 加密一次性回传票据
 */

const GOOGLE_AUTH_URL = 'https://accounts.google.com/o/oauth2/v2/auth';
const GOOGLE_TOKEN_URL = 'https://oauth2.googleapis.com/token';
const GOOGLE_ABOUT_URL =
  'https://www.googleapis.com/drive/v3/about?fields=user(emailAddress)';
const DRIVE_SCOPE = 'https://www.googleapis.com/auth/drive.file';
const PANEL_CALLBACK_PATH = '/api/backups/channels/gdrive/oauth/callback';
const STATE_TTL_MS = 10 * 60 * 1000;
const TICKET_TTL_MS = 5 * 60 * 1000;

const te = new TextEncoder();
const td = new TextDecoder();

function toB64Url(bytes) {
  let str = '';
  for (let i = 0; i < bytes.length; i++) str += String.fromCharCode(bytes[i]);
  return btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function fromB64Url(str) {
  const pad = '='.repeat((4 - (str.length % 4)) % 4);
  const bin = atob(str.replace(/-/g, '+').replace(/_/g, '/') + pad);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

async function importAesKey(secret) {
  const hash = await crypto.subtle.digest('SHA-256', te.encode(secret));
  return crypto.subtle.importKey('raw', hash, { name: 'AES-GCM' }, false, [
    'encrypt',
    'decrypt',
  ]);
}

async function seal(secret, obj) {
  const key = await importAesKey(secret);
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const plain = te.encode(JSON.stringify(obj));
  const cipher = new Uint8Array(
    await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plain),
  );
  const combined = new Uint8Array(iv.length + cipher.length);
  combined.set(iv, 0);
  combined.set(cipher, iv.length);
  return toB64Url(combined);
}

async function unseal(secret, token) {
  const raw = fromB64Url(token);
  if (raw.length < 13) throw new Error('invalid token');
  const key = await importAesKey(secret);
  const plain = await crypto.subtle.decrypt(
    { name: 'AES-GCM', iv: raw.slice(0, 12) },
    key,
    raw.slice(12),
  );
  return JSON.parse(td.decode(plain));
}

function isValidReturnTo(raw) {
  try {
    const u = new URL(raw);
    return (
      (u.protocol === 'http:' || u.protocol === 'https:') &&
      u.pathname === PANEL_CALLBACK_PATH &&
      !u.username &&
      !u.password
    );
  } catch {
    return false;
  }
}

function jsonResp(data, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: {
      'Content-Type': 'application/json; charset=utf-8',
      'Cache-Control': 'no-store',
    },
  });
}

function htmlResp(title, bodyHtml) {
  const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>${title}</title>
<style>body{font:15px/1.7 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;max-width:720px;margin:48px auto;padding:0 20px;color:#1f2329;background:#fff}
h1{font-size:24px;margin-bottom:8px}h2{font-size:17px;margin-top:28px}a{color:#1677ff}footer{margin-top:40px;padding-top:16px;border-top:1px solid #e5e6eb;color:#86909c;font-size:13px}</style></head>
<body>${bodyHtml}<footer><a href="/">Home</a> &middot; <a href="/privacy">Privacy Policy</a> &middot; <a href="/terms">Terms of Service</a></footer></body></html>`;
  return new Response(html, {
    status: 200,
    headers: { 'Content-Type': 'text/html; charset=utf-8' },
  });
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);

    // 公开静态页：满足 Google OAuth 生产发布所需的首页、隐私政策与服务条款
    if (request.method === 'GET' && url.pathname === '/') {
      return htmlResp(
        'EzPanel — Google Drive Backup OAuth Relay',
        `<h1>EzPanel Google Drive Backup</h1>
<p>This service is the stateless OAuth 2.0 relay for <strong>EzPanel</strong>, a self-hosted server management panel.</p>
<p>It allows EzPanel administrators to authorize their own Google Drive account for automated server backups using the minimal <code>drive.file</code> scope (access only to backup files created by EzPanel).</p>
<p>No user credentials, OAuth tokens, or backup files are stored on this relay.</p>`,
      );
    }
    if (request.method === 'GET' && url.pathname === '/privacy') {
      return htmlResp(
        'Privacy Policy — EzPanel Google Drive Backup',
        `<h1>Privacy Policy</h1>
<p><strong>EzPanel Google Drive OAuth Relay</strong> is a stateless OAuth helper used solely to connect your self-hosted EzPanel instance to your own Google Drive account for backup storage.</p>
<h2>1. Data Accessed</h2>
<p>We request only the minimal <code>https://www.googleapis.com/auth/drive.file</code> permission so EzPanel can upload, list, download, and delete backup files that EzPanel itself creates. EzPanel cannot read or modify your other Google Drive files.</p>
<h2>2. Data Storage &amp; Retention</h2>
<p>This relay service has no database and does <strong>not</strong> store your Google account email, OAuth refresh tokens, access tokens, or backup files. Tokens are encrypted and stored exclusively inside your own self-hosted EzPanel server. All backup file transfers occur directly between your server and Google Drive.</p>
<h2>3. Data Sharing</h2>
<p>We do not sell, share, or transfer any Google user data to third parties. Use of information received from Google APIs adheres to the <a href="https://developers.google.com/terms/api-services-user-data-policy">Google API Services User Data Policy</a>, including the Limited Use requirements.</p>
<h2>4. Revoking Access</h2>
<p>You may revoke EzPanel's access at any time from your <a href="https://myaccount.google.com/permissions">Google Account Permissions</a> page or by deleting the backup channel in EzPanel.</p>`,
      );
    }
    if (request.method === 'GET' && url.pathname === '/terms') {
      return htmlResp(
        'Terms of Service — EzPanel Google Drive Backup',
        `<h1>Terms of Service</h1>
<p>This OAuth relay is provided as-is to assist self-hosted EzPanel users in authorizing their own Google Drive accounts for server backups.</p>
<p>You are responsible for the backup data stored in your Google Drive account and for complying with Google's Terms of Service. You may discontinue use and revoke authorization at any time.</p>`,
      );
    }

    const { GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, RELAY_TICKET_SECRET } = env;
    if (!GOOGLE_CLIENT_ID || !GOOGLE_CLIENT_SECRET || !RELAY_TICKET_SECRET) {
      return jsonResp({ error: 'relay_not_configured' }, 500);
    }

    // 1. 发起授权：面板跳到 GET /gdrive/start?return_to=...&state=...
    if (request.method === 'GET' && url.pathname === '/gdrive/start') {
      const returnTo = url.searchParams.get('return_to') || '';
      const panelState = url.searchParams.get('state') || '';
      if (!isValidReturnTo(returnTo) || !panelState || panelState.length > 128) {
        return jsonResp({ error: 'invalid_return_to_or_state' }, 400);
      }
      const wrappedState = await seal(RELAY_TICKET_SECRET, {
        returnTo,
        panelState,
        exp: Date.now() + STATE_TTL_MS,
      });
      const redirectUri = `${url.origin}/gdrive/callback`;
      const authParams = new URLSearchParams({
        client_id: GOOGLE_CLIENT_ID,
        redirect_uri: redirectUri,
        response_type: 'code',
        scope: DRIVE_SCOPE,
        access_type: 'offline',
        prompt: 'consent',
        include_granted_scopes: 'true',
        state: wrappedState,
      });
      return Response.redirect(`${GOOGLE_AUTH_URL}?${authParams}`, 302);
    }

    // 2. Google 回调：换取 refresh_token 并以加密短时 ticket 跳回用户面板
    if (request.method === 'GET' && url.pathname === '/gdrive/callback') {
      const wrappedState = url.searchParams.get('state') || '';
      const code = url.searchParams.get('code') || '';
      const oauthErr = url.searchParams.get('error') || '';
      let st;
      try {
        st = await unseal(RELAY_TICKET_SECRET, wrappedState);
        if (!st || Date.now() > st.exp || !isValidReturnTo(st.returnTo)) {
          return jsonResp({ error: 'state_expired' }, 400);
        }
      } catch {
        return jsonResp({ error: 'invalid_state' }, 400);
      }

      const back = new URL(st.returnTo);
      back.searchParams.set('state', st.panelState);
      if (oauthErr || !code) {
        back.searchParams.set('error', oauthErr || 'missing_code');
        return Response.redirect(back.toString(), 302);
      }

      const tokenRes = await fetch(GOOGLE_TOKEN_URL, {
        method: 'POST',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({
          code,
          client_id: GOOGLE_CLIENT_ID,
          client_secret: GOOGLE_CLIENT_SECRET,
          redirect_uri: `${url.origin}/gdrive/callback`,
          grant_type: 'authorization_code',
        }),
      });
      const tokenBody = await tokenRes.json().catch(() => ({}));
      if (!tokenRes.ok || !tokenBody.refresh_token) {
        back.searchParams.set(
          'error',
          tokenBody.error_description || tokenBody.error || 'token_exchange_failed',
        );
        return Response.redirect(back.toString(), 302);
      }

      let email = '';
      if (tokenBody.access_token) {
        try {
          const aboutRes = await fetch(GOOGLE_ABOUT_URL, {
            headers: { Authorization: `Bearer ${tokenBody.access_token}` },
          });
          if (aboutRes.ok) {
            const about = await aboutRes.json();
            email = about?.user?.emailAddress || '';
          }
        } catch {
          // 邮箱查询失败不影响授权
        }
      }

      const ticket = await seal(RELAY_TICKET_SECRET, {
        refreshToken: tokenBody.refresh_token,
        email,
        exp: Date.now() + TICKET_TTL_MS,
      });
      back.searchParams.set('ticket', ticket);
      return Response.redirect(back.toString(), 302);
    }

    // 3. 面板后端兑换一次性 ticket -> 返回 refresh_token 与邮箱
    if (request.method === 'POST' && url.pathname === '/gdrive/claim') {
      const body = await request.json().catch(() => ({}));
      if (!body.ticket) return jsonResp({ error: 'missing_ticket' }, 400);
      try {
        const data = await unseal(RELAY_TICKET_SECRET, body.ticket);
        if (!data || Date.now() > data.exp || !data.refreshToken) {
          return jsonResp({ error: 'ticket_expired' }, 400);
        }
        return jsonResp({
          refresh_token: data.refreshToken,
          email: data.email || '',
        });
      } catch {
        return jsonResp({ error: 'invalid_ticket' }, 400);
      }
    }

    // 4. 面板后端定时备份时用 refresh_token 换取最新 access_token
    if (request.method === 'POST' && url.pathname === '/gdrive/refresh') {
      const body = await request.json().catch(() => ({}));
      if (!body.refresh_token) {
        return jsonResp({ error: 'missing_refresh_token' }, 400);
      }
      const tokenRes = await fetch(GOOGLE_TOKEN_URL, {
        method: 'POST',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({
          client_id: GOOGLE_CLIENT_ID,
          client_secret: GOOGLE_CLIENT_SECRET,
          refresh_token: body.refresh_token,
          grant_type: 'refresh_token',
        }),
      });
      const tokenBody = await tokenRes.json().catch(() => ({}));
      if (!tokenRes.ok || !tokenBody.access_token) {
        return jsonResp(
          {
            error:
              tokenBody.error_description ||
              tokenBody.error ||
              'refresh_failed',
          },
          tokenRes.status || 400,
        );
      }
      return jsonResp({
        access_token: tokenBody.access_token,
        expires_in: tokenBody.expires_in || 3600,
      });
    }

    return jsonResp({ error: 'not_found' }, 404);
  },
};
