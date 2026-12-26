# EzPanel Google Drive OAuth 中转服务（Cloudflare Worker）

部署此无状态 Worker（无需 KV / 数据库，免费额度即可运行）后，任何 EzPanel 实例（包括内网 IP 如 `http://192.168.10.97:8513`）都可以实现**零配置一键跳转登录 Google Drive 并自动回跳绑定**。

## 3 步部署

### 第 1 步：在 Google Cloud Console 创建 OAuth 客户端
1. 打开 [Google Cloud Console → API 和服务 → 凭据](https://console.cloud.google.com/apis/credentials)，确保已启用 **Google Drive API**。
2. 点击 **创建凭据 → OAuth 客户端 ID**，应用类型选 **Web 应用**。
3. 在「已获授权的重定向 URI」中添加：
   ```text
   https://<你的Worker域名>/gdrive/callback
   ```
4. 保存并复制生成的 `Client ID` 和 `Client Secret`。

### 第 2 步：部署 Cloudflare Worker 并写入密钥
在当前目录执行：
```bash
cd deploy/gdrive-oauth-relay
npx wrangler login
npx wrangler deploy
npx wrangler secret put GOOGLE_CLIENT_ID
npx wrangler secret put GOOGLE_CLIENT_SECRET
npx wrangler secret put RELAY_TICKET_SECRET   # 任意输入 32 位以上随机字符串
```

### 第 3 步：在 EzPanel 中启用中转地址
- **编译期内置（推荐正式版）**：
  ```bash
  go build -ldflags "-X ezpanel/internal/module/backup.defaultGDriveRelayURL=https://<你的Worker域名>" ./cmd/ezpanel
  ```
- **运行时环境变量（开发机快速测试）**：
  在 `/etc/systemd/system/ezpanel.service` 的 `[Service]` 下添加：
  ```ini
  Environment=EZPANEL_GDRIVE_OAUTH_RELAY=https://<你的Worker域名>
  ```
  然后执行 `systemctl daemon-reload && systemctl restart ezpanel`。
