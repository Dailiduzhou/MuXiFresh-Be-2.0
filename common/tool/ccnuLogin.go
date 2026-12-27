package tool

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/anaskhan96/soup"
)

func CCNULogin(sid, password string) bool {
	return CCNULoginWithContext(context.Background(), sid, password)
}

func CCNULoginWithContext(ctx context.Context, sid, password string) bool {
	return ccnuLogin(ctx, "https://account.ccnu.edu.cn", sid, password)
}

func ccnuLogin(ctx context.Context, origin, sid, password string) bool {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return false
	}
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	const query = "?service=http%3A%2F%2Fone.ccnu.edu.cn%2Fcas%2Flogin_portal"
	login := origin + "/cas/login"
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, login+query, nil)
	if err != nil {
		return false
	}
	page, err := client.Do(get)
	if err != nil {
		return false
	}
	defer page.Body.Close()
	if page.StatusCode != http.StatusOK {
		return false
	}
	html, err := io.ReadAll(io.LimitReader(page.Body, 2<<20))
	if err != nil {
		return false
	}
	js, lt, ok := parseCasLogin(string(html))
	if !ok {
		return false
	}
	form := url.Values{"username": {sid}, "password": {password}, "lt": {lt}, "execution": {"e1s1"}, "_eventId": {"submit"}, "submit": {"登录"}}
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, login+";jsessionid="+url.PathEscape(js)+query, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	jar.SetCookies(post.URL, []*http.Cookie{{Name: "JSESSIONID", Value: js, Path: "/cas"}})
	post.Header.Set("Origin", origin)
	post.Header.Set("Referer", get.URL.String())
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(post)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK && len(resp.Cookies()) > 0
}

// jsessionidPattern 从 script src 中提取 jsessionid 值：大小写不敏感，
// 要求参数名位于行首或 ; ? & 之后，值遇分隔符截断。
var jsessionidPattern = regexp.MustCompile(`(?i)(?:^|[;?&])jsessionid=([^;?&#]*)`)

// parseCasLogin 从 CCNU CAS 登录页解析 jsessionid（js）与 lt 参数（st）。
// 页面结构不匹配或 HTML 缺失时返回 ok=false，避免对 soup 结果越界访问。
func parseCasLogin(html string) (js, st string, ok bool) {
	doc := soup.HTMLParse(html)
	casBody := doc.Find("body", "id", "cas")
	if casBody.Pointer == nil {
		return "", "", false
	}
	for _, sc := range casBody.FindAll("script") {
		if m := jsessionidPattern.FindStringSubmatch(sc.Attrs()["src"]); m != nil {
			js = m[1]
			break
		}
	}
	if js == "" {
		return "", "", false
	}
	logo := doc.Find("div", "class", "logo")
	if logo.Pointer == nil {
		return "", "", false
	}
	for _, in := range logo.FindAll("input") {
		attrs := in.Attrs()
		if attrs["name"] == "lt" && attrs["value"] != "" {
			return js, attrs["value"], true
		}
	}
	return "", "", false
}
