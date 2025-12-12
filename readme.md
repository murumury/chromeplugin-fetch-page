
# chromeplugin-fetch-page · MCP Server

A **Vivgrid Serverless MCP Tool** for fetching web page content and providing structured results.
Supports: Main content extraction, multiple fetch modes (article / full / outline / chunks), GitHub-specific parsing, Juejin-specific parsing, headless rendering fallback, and LLM-friendly output.

---

## 🚀 Introduction

This MCP server can:

* Fetch web page content via URL
* Automatically clean DOM and extract:
  * **Title**
  * **Meta Description**
  * **Main Content**
  * **Page Structure (Headings)**
  * **Chunks (suitable for long text / RAG)**
* Content specialization for specific sites: e.g., GitHub / Juejin
* Headless rendering fallback for anti-crawler sites (e.g., Zhihu)
* Formatted output, suitable for LLM calls, browser plugins, Agents, etc.

---

# 🧩 Directory Structure

```
chromeplugin-fetch-page/
│
├── app.go               # Main code (MCP server)
├── go.mod               # Go module file
├── go.sum
│
├── example.yc.yml       # Template for deployment to Vivgrid
├── .gitignore           # Ignores yc.yml (contains secret)
│
└── README.md            # This document
```

---

# ⚙️ Local Development

You can run this MCP server locally to test functionality or use it with a local MCP client.

### **Prerequisites**

* Install Go ≥ 1.22
* Install YoMo CLI (Vivgrid uses YoMo's serverless runtime)

```bash
brew install yomo
```

* Optional: If you want to enable headless rendering, you need to run a local `RENDER_ENDPOINT` (e.g., Playwright/Chromium)

---

## **1️⃣ Clone the Repository**

```bash
git clone https://github.com/yourname/chromeplugin-fetch-page.git
cd chromeplugin-fetch-page
```

---

## **2️⃣ Create Local Configuration**

Copy the template file:

```bash
cp example.yc.yml yc.yml
```

Edit `yc.yml` and fill in your own Vivgrid secret:

```
secret: viv-xxxxxx-your-secret-here
tool: chromeplugin-fetch-page
```

⚠️ Note:
**Do not commit `yc.yml` to GitHub**. The repository has ignored this file so your secret will not be leaked.

---

## **3️⃣ Start MCP Server Locally**

Run using YoMo:

```bash
yomo run -r go app.go
```

On successful startup, you will see output similar to:

```
YoMo Stream Function build successful!
Serverless LLM Function is running...
[sfn] waiting for request...
```

Now the MCP server is ready to be called by your MCP client / browser plugin.

---

# ☁️ Deploy to Vivgrid (Recommended)

Vivgrid automatically handles:

* Geo-distribution of the MCP server
* High availability
* Automatic horizontal scaling
* Turning it into an always-connectable MCP endpoint (SSE)

---

## **1️⃣ Ensure yc.yml has the correct secret**

Your local `yc.yml` content should look like:

```yaml
secret: viv-your-secret-here
tool: chromeplugin-fetch-page
```

---

## **2️⃣ Deploy to Vivgrid**

Execute directly:

```bash
yc deploy app.go
```

On success, you will see:

```
Deploy successful
MCP endpoint: https://api.vivgrid.com/mcp/v1/<your-tool-id>/sse
```

---

# 🔌 Usage in Plugin or LLM

In the Vivgrid Console (Serverless MCP page), you will see your dedicated SSE endpoint, for example:

```
https://api.vivgrid.com/mcp/v1/xxx/sse
```

Enter this URL into your:

* Browser plugin's "MCP Server URL"
* Or MCP client configuration in LLM / Application

Then you can call the `chromeplugin-fetch-page` tool, for example:

```json
{
  "url": "https://juejin.cn/post/123456",
  "mode": "article"
}
```

It returns structured JSON content, which is very suitable for LLM consumption.

---

# 🔧 Available Fetch Modes

| mode         | Description                                      |
| ------------ | ------------------------------------------------ |
| **article**  | Extract main content (Default)                   |
| **full**     | Full page text                                   |
| **metadata** | Return meta only, no content                     |
| **outline**  | Extract heading structure                        |
| **chunks**   | Chunked output, suitable for long articles or RAG|
| **render**   | Force use of headless rendering                  |

---

# 🔐 Security

* **Do not commit `yc.yml` to GitHub (it is ignored)**
* The key is only used for deployment, not for local builds
* Vivgrid MCP endpoint automatically isolates different application environments
* The open-source version of the project contains absolutely no secrets
