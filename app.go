package main

import (
    "encoding/json"
    "errors"
    "io"
    "log/slog"
    "net/http"
    neturl "net/url"
    "os"
    "strings"
    "time"

    "github.com/PuerkitoBio/goquery"
    "github.com/yomorun/yomo/serverless"
)

// 输入参数
type LLMArguments struct {
    URL  string `json:"url" jsonschema:"description=要抓取的网页 URL"`
    Mode string `json:"mode" jsonschema:"description=抓取模式: article|full|metadata|outline|chunks|render, 默认 article"`
}

// Heading 表示页面里的一些标题（可选）
type Heading struct {
    Level string `json:"level"`
    Text  string `json:"text"`
}

// Chunk 表示拆分后的内容片段，方便长文本处理
type Chunk struct {
    ID    int    `json:"id"`
    Text  string `json:"text"`
    Start int    `json:"start"`
    End   int    `json:"end"`
}

// 返回结果：给 LLM 用的结构化页面信息
type FetchResult struct {
    URL         string    `json:"url"`
    Mode        string    `json:"mode"`
    Title       string    `json:"title"`
    Description string    `json:"description"`
    Content     string    `json:"content"`
    Length      int       `json:"length"`
    Headings    []Heading `json:"headings,omitempty"`
    Chunks      []Chunk   `json:"chunks,omitempty"`
}

// 给 LLM 的工具描述
func Description() string {
    return `Fetch a web page by URL, extract main content/metadata/headings, and optionally outline or chunks, to provide clean context for LLM.`
}

// 告诉 Vivgrid：参数结构
func InputSchema() any {
    return &LLMArguments{}
}

// 入口：真正逻辑从这里开始
func Handler(ctx serverless.Context) {
    var args LLMArguments
    if err := ctx.ReadLLMArguments(&args); err != nil {
        slog.Error("read-args-failed", "err", err)
        ctx.WriteLLMResult(`{"error":"invalid arguments"}`)
        return
    }

    if args.URL == "" {
        ctx.WriteLLMResult(`{"error":"url is required"}`)
        return
    }

    if args.Mode == "" {
        args.Mode = "article"
    }

    slog.Info("fetch-page-tool-called", "url", args.URL, "mode", args.Mode)

    // 调用真正的抓网页逻辑
    res, err := fetchAndParsePage(args.URL, args.Mode)
    if err != nil {
        slog.Error("fetch-page-failed", "err", err, "url", args.URL)
        // 这里简单一点：把错误信息返回给上层
        b, _ := json.Marshal(map[string]string{
            "error": err.Error(),
            "url":   args.URL,
        })
        ctx.WriteLLMResult(string(b))
        return
    }

    // 序列化结构体为 JSON 字符串
    b, err := json.Marshal(res)
    if err != nil {
        slog.Error("marshal-result-failed", "err", err)
        ctx.WriteLLMResult(`{"error":"failed to marshal result"}`)
        return
    }

    ctx.WriteLLMResult(string(b))
}

// fetchAndParsePage 抓取 URL 对应网页，并按 mode 提取正文（支持 headless 渲染回退）
func fetchAndParsePage(urlStr, mode string) (*FetchResult, error) {
    if !strings.HasPrefix(urlStr, "http://") && !strings.HasPrefix(urlStr, "https://") {
        return nil, errors.New("url must start with http:// or https://")
    }

    // 解析 URL，判断站点特性
    var isGithub bool
    var isContentSite bool // 内容为主的站点（如掘金等）
    var isAntiCrawler bool // 比如知乎这类需要 headless 的站点

    if u, err := neturl.Parse(urlStr); err == nil {
        host := strings.ToLower(u.Host)
        if host == "github.com" || strings.HasSuffix(host, ".github.com") {
            isGithub = true
        }
        if host == "juejin.cn" || strings.HasSuffix(host, ".juejin.cn") {
            isContentSite = true
        }
        if host == "zhihu.com" || strings.HasSuffix(host, ".zhihu.com") {
            isAntiCrawler = true
        }
    }

    // 是否启用 headless 渲染：
    // 1) mode 显式指定为 render
    // 2) 站点本身就属于 anti-crawler（比如知乎）
    useRender := mode == "render" || isAntiCrawler

    // 先尝试直接 HTTP 抓取
    client := &http.Client{
        Timeout: 15 * time.Second,
    }

    req, err := http.NewRequest(http.MethodGet, urlStr, nil)
    if err != nil {
        if useRender {
            return fetchAndParseWithRendered(urlStr, mode, isGithub, isContentSite)
        }
        return nil, err
    }

    // 伪装一下浏览器，防止简单的 User-Agent 限制
    req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; chromeplugin-fetch-page/1.0)")

    resp, err := client.Do(req)
    if err != nil {
        if useRender {
            return fetchAndParseWithRendered(urlStr, mode, isGithub, isContentSite)
        }
        return nil, err
    }
    defer resp.Body.Close()

    if resp.StatusCode < 200 || resp.StatusCode >= 300 {
        if useRender {
            return fetchAndParseWithRendered(urlStr, mode, isGithub, isContentSite)
        }
        return nil, errors.New("bad status: " + resp.Status)
    }

    doc, err := goquery.NewDocumentFromReader(resp.Body)
    if err != nil {
        if useRender {
            return fetchAndParseWithRendered(urlStr, mode, isGithub, isContentSite)
        }
    }

    return buildResultFromDoc(urlStr, mode, doc, isGithub, isContentSite)
}

// fetchAndParseWithRendered 使用 headless 渲染服务抓取页面，再复用统一解析逻辑
func fetchAndParseWithRendered(urlStr, mode string, isGithub, isContentSite bool) (*FetchResult, error) {
    html, err := fetchRenderedHTML(urlStr)
    if err != nil {
        return nil, err
    }
    doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
    if err != nil {
        return nil, err
    }
    return buildResultFromDoc(urlStr, mode, doc, isGithub, isContentSite)
}

// buildResultFromDoc 从已经获取的 DOM 文档构建 FetchResult
func buildResultFromDoc(urlStr, mode string, doc *goquery.Document, isGithub, isContentSite bool) (*FetchResult, error) {
    // 标题
    title := strings.TrimSpace(doc.Find("title").First().Text())

    // meta description
    description := strings.TrimSpace(
        doc.Find(`meta[name="description"]`).AttrOr("content", ""),
    )

    var content string
    var headings []Heading

    switch mode {
    case "full":
        content, headings = extractFullPage(doc)
    case "metadata":
        // 只要 meta，不抽正文
        content = ""
        headings = nil
    case "outline":
        fallthrough
    case "chunks":
        fallthrough
    case "article":
        fallthrough
    case "render":
        fallthrough
    default:
        if isGithub {
            content, headings = extractGithubContent(doc)
        } else if isContentSite {
            content, headings = extractJuejinContent(doc)
        } else {
            content, headings = extractArticleLike(doc)
        }
    }

    content = strings.TrimSpace(content)
    if len(content) > 400000 {
        // 简单截断，防止太长撑爆后续上下文
        content = content[:400000]
    }

    res := &FetchResult{
        URL:         urlStr,
        Mode:        mode,
        Title:       title,
        Description: description,
        Content:     content,
        Length:      len(content),
        Headings:    headings,
    }

    // chunks 模式：在正文基础上做分块
    if mode == "chunks" && content != "" {
        res.Chunks = splitToChunks(content, 1200)
    }

    return res, nil
}

// fetchRenderedHTML 调用外部 headless 渲染服务，获取完整渲染后的 HTML
// 约定：使用环境变量 RENDER_ENDPOINT 指定渲染服务地址，如：
//   RENDER_ENDPOINT=http://localhost:3000/render
// 渲染服务接收 GET 参数 ?url=目标URL，返回渲染后的 HTML 文本。
func fetchRenderedHTML(targetURL string) (string, error) {
    endpoint := strings.TrimSpace(os.Getenv("RENDER_ENDPOINT"))
    if endpoint == "" {
        return "", errors.New("render mode requested or anti-crawler site, but RENDER_ENDPOINT is not set")
    }

    // 拼接渲染服务请求地址
    u, err := neturl.Parse(endpoint)
    if err != nil {
        return "", err
    }
    q := u.Query()
    q.Set("url", targetURL)
    u.RawQuery = q.Encode()

    client := &http.Client{
        Timeout: 30 * time.Second,
    }

    req, err := http.NewRequest(http.MethodGet, u.String(), nil)
    if err != nil {
        return "", err
    }
    req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

    resp, err := client.Do(req)
    if err != nil {
        return "", err
    }
    defer resp.Body.Close()

    if resp.StatusCode < 200 || resp.StatusCode >= 300 {
        return "", errors.New("render service bad status: " + resp.Status)
    }

    body, err := io.ReadAll(resp.Body)
    if err != nil {
        return "", err
    }

    return string(body), nil
}

// extractFullPage 提取整个 body 里的文本 + 标题
func extractFullPage(doc *goquery.Document) (string, []Heading) {
    body := doc.Find("body")
    if body.Length() == 0 {
        return "", nil
    }
    return extractTextAndHeadings(body)
}

// extractArticleLike 尝试只抽「正文区域」（main/article/常见容器）
func extractArticleLike(doc *goquery.Document) (string, []Heading) {
    selectors := []string{
        "main",
        "article",
        "[role='main']",
        ".article",
        ".post",
        ".content",
        "#content",
    }

    for _, sel := range selectors {
        node := doc.Find(sel).First()
        if node.Length() > 0 {
            return extractTextAndHeadings(node)
        }
    }

    // 找不到明显的正文容器，退回全页模式
    return extractFullPage(doc)
}

// extractTextAndHeadings 从给定选择器中抽取正文文本 + heading
func extractTextAndHeadings(sel *goquery.Selection) (string, []Heading) {
    var paragraphs []string
    var headings []Heading

    // 抽标题
    sel.Find("h1, h2, h3, h4").Each(func(i int, s *goquery.Selection) {
        text := strings.TrimSpace(s.Text())
        if text != "" {
            level := goquery.NodeName(s)
            headings = append(headings, Heading{
                Level: level,
                Text:  text,
            })
        }
    })

    // 抽正文段落（优先 p / li）
    sel.Find("p, li").Each(func(i int, s *goquery.Selection) {
        text := strings.TrimSpace(s.Text())
        if text != "" {
            paragraphs = append(paragraphs, text)
        }
    })

    // 如果完全没有 p/li 文本，尝试从 div 里抽取较长的文本块
    if len(paragraphs) == 0 {
        sel.Find("div").Each(func(i int, s *goquery.Selection) {
            text := strings.TrimSpace(s.Text())
            // 避免把特别短的、导航类的内容也当正文
            if text != "" && len([]rune(text)) > 40 {
                paragraphs = append(paragraphs, text)
            }
        })
    }

    content := strings.Join(paragraphs, "\n\n")
    return content, headings
}

// extractGithubContent 针对 GitHub 页面做一个简单特化：优先抽 README / issue 正文等 markdown 内容
func extractGithubContent(doc *goquery.Document) (string, []Heading) {
    node := doc.Find(".markdown-body").First()
    if node.Length() == 0 {
        // 找不到 markdown 容器，就退回通用逻辑
        return extractArticleLike(doc)
    }
    return extractTextAndHeadings(node)
}

// extractJuejinContent 针对掘金页面做特化：优先抽文章正文区域
func extractJuejinContent(doc *goquery.Document) (string, []Heading) {
    // 掘金常见的正文容器选择器（尽量宽松一些）
    selectors := []string{
        ".article-area",
        ".article-content",
        ".markdown-body",
        "article",
    }

    for _, sel := range selectors {
        node := doc.Find(sel).First()
        if node.Length() > 0 {
            return extractTextAndHeadings(node)
        }
    }

    // 如果没命中特化容器，就退回通用逻辑
    return extractArticleLike(doc)
}

// splitToChunks 将长文本拆成若干块，方便 LLM 分段处理
func splitToChunks(text string, maxLen int) []Chunk {
    if text == "" || maxLen <= 0 {
        return nil
    }

    paragraphs := strings.Split(text, "\n\n")
    var chunks []Chunk

    var buf strings.Builder
    start := 0
    id := 0

    flush := func() {
        if buf.Len() == 0 {
            return
        }
        s := buf.String()
        end := start + len(s)
        chunks = append(chunks, Chunk{
            ID:    id,
            Text:  s,
            Start: start,
            End:   end,
        })
        id++
        start = end
        buf.Reset()
    }

    for _, p := range paragraphs {
        p = strings.TrimSpace(p)
        if p == "" {
            continue
        }

        // 如果当前段落本身就比 maxLen 长，直接作为一个 chunk 刷新
        if len(p) >= maxLen {
            flush()
            chunks = append(chunks, Chunk{
                ID:    id,
                Text:  p,
                Start: start,
                End:   start + len(p),
            })
            id++
            start += len(p)
            continue
        }

        // 预估加上这一段后是否会超过 maxLen
        if buf.Len() > 0 && buf.Len()+2+len(p) > maxLen {
            flush()
        }

        if buf.Len() > 0 {
            buf.WriteString("\n\n")
        }
        buf.WriteString(p)
    }

    // 剩余内容
    flush()

    return chunks
}