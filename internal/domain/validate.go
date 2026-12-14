package domain

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var headerName = regexp.MustCompile("^[A-Za-z0-9-]{1,64}$")

func (s *Site) Validate(allowHTTP bool) error {
	s.Name = strings.TrimSpace(s.Name)
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if s.Name == "" || len(s.Name) > 120 {
		return fmt.Errorf("站点名称应为 1 至 120 个字节")
	}
	u, err := url.Parse(s.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" || u.Opaque != "" {
		return fmt.Errorf("站点地址只能包含协议、主机和可选端口")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "https" && !(allowHTTP && u.Scheme == "http") {
		return fmt.Errorf("站点必须使用 HTTPS；本地测试可显式启用 HTTP")
	}
	if err = canonicalHost(u); err != nil {
		return fmt.Errorf("站点主机或端口无效：%w", err)
	}
	s.BaseURL = u.String()
	template := lookupTemplate(s.TemplateID)
	protocol, ok := template.protocol(s.Adapter)
	if !ok {
		return fmt.Errorf("请选择有效的平台模板和签到方式")
	}
	if s.Transport != "http" && s.Transport != "browser" {
		return fmt.Errorf("执行方式必须是 http 或 browser")
	}
	if protocol.BrowserOnly && s.Transport != "browser" {
		return fmt.Errorf("该签到方式需要浏览器执行")
	}
	if template.Platform == "sub2api" && (s.CheckInPath != protocol.Path || s.UserHeader != "" || s.QuotaPerUnit != SubUnits) {
		return fmt.Errorf("请使用所选 Sub2API 协议的路径及换算比例")
	}
	if s.Adapter == "arcane" && s.BaseURL != template.Site.BaseURL {
		return fmt.Errorf("ArcaneAI 只允许官方主站地址")
	}
	for _, p := range []string{s.LoginPath, s.LoginAPIPath, s.CheckInPath, s.UserInfoPath} {
		if p != "" {
			if err := ValidatePath(p); err != nil {
				return err
			}
		}
	}
	if s.LoginPath == "" || s.LoginAPIPath == "" || s.UserInfoPath == "" {
		return fmt.Errorf("登录页面、登录接口和用户信息路径不能为空")
	}
	if s.Adapter != "agentrouter" && s.CheckInPath == "" {
		return fmt.Errorf("签到路径不能为空")
	}
	if template.Platform != "sub2api" && !headerName.MatchString(s.UserHeader) {
		return fmt.Errorf("无效的用户 ID 请求头")
	}
	switch strings.ToLower(s.UserHeader) {
	case "cookie", "authorization", "host", "origin", "referer", "content-length", "connection", "content-type":
		return fmt.Errorf("用户 ID 请求头不能覆盖认证或协议头")
	}
	if s.QuotaPerUnit < 1 || s.QuotaPerUnit > 1000000000000 {
		return fmt.Errorf("额度换算比例应大于 0")
	}
	if len(s.Unit) == 0 || len(s.Unit) > 16 {
		return fmt.Errorf("额度单位应为 1 至 16 个字节")
	}
	for _, selector := range []string{s.Selectors.LoginEntry, s.Selectors.Username, s.Selectors.Password, s.Selectors.Submit, s.Selectors.GitHub, s.Selectors.LinuxDO, s.Selectors.CheckIn, s.Selectors.Success, s.Selectors.Already} {
		if len(selector) > 1000 {
			return fmt.Errorf("页面选择器过长")
		}
	}
	return nil
}

func ValidatePath(p string) error {
	u, err := url.Parse(p)
	if err != nil || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n") || u.IsAbs() || u.Host != "" || u.Fragment != "" || len(p) > 1024 {
		return fmt.Errorf("接口路径必须是同站点的 / 开头相对路径")
	}
	if strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") {
		return fmt.Errorf("接口路径不能指向其他站点")
	}
	return nil
}

func (c Credentials) Validate(site Site) error {
	if site.Adapter == "x666" && c.Method != "cookie" {
		return fmt.Errorf("薄荷签到请选择浏览器会话 / Cookie，在 up.x666.me 用 LinuxDO 登录并保存会话，或填入该页面的 userToken")
	}
	t := lookupTemplate(site.TemplateID)
	if t == nil || !slices.Contains(t.Methods, c.Method) {
		return fmt.Errorf("该平台不支持所选登录方式")
	}
	if len(c.Username) > 320 || len(c.Password) > 4096 || len(c.CookieHeader) > 32768 || len(c.Token) > 16384 || len(c.APIUser) > 64 || len(c.UserAgent) > 1024 {
		return fmt.Errorf("凭据字段过长")
	}
	if strings.ContainsAny(c.APIUser+c.Token+c.CookieHeader+c.UserAgent, "\r\n") {
		return fmt.Errorf("凭据不能包含换行")
	}
	if c.CookieHeader != "" {
		req := http.Request{Header: http.Header{"Cookie": []string{c.CookieHeader}}}
		if len(req.Cookies()) == 0 {
			return fmt.Errorf("Cookie 应为 name=value; name2=value2 格式")
		}
	}
	if c.Method == "password" && (c.Username == "" || c.Password == "") {
		return fmt.Errorf("密码登录需要用户名和密码")
	}
	return c.ValidateSession()
}

const MaxSessionBytes = 2 << 20
const MaxStorageEntries = 2048

// ValidateSession bounds persisted browser data independently of auth method.
// Existing oversized sessions remain readable; replacements must fit this budget.
func (c Credentials) ValidateSession() error {
	if len(c.Cookies) > 300 || len(c.Storage) > 4 {
		return fmt.Errorf("%w（最多 300 个 Cookie、4 个来源）", ErrSessionLimit)
	}
	bytes := len(c.Username) + len(c.Password) + len(c.CookieHeader) + len(c.APIUser) + len(c.Token) + len(c.UserAgent)
	for _, cookie := range c.Cookies {
		bytes += len(cookie.Name) + len(cookie.Value) + len(cookie.Domain) + len(cookie.Path) + len(cookie.SameSite)
	}
	entries := 0
	for origin, values := range c.Storage {
		bytes += len(origin)
		entries += len(values)
		for key, value := range values {
			bytes += len(key) + len(value)
		}
	}
	if bytes > MaxSessionBytes || entries > MaxStorageEntries {
		return fmt.Errorf("%w（最多 2 MiB、2048 个存储项）", ErrSessionLimit)
	}
	return nil
}

func (s Settings) Validate() error {
	if s.Concurrency < 1 || s.Concurrency > 4 {
		return fmt.Errorf("并发数应为 1 至 4")
	}
	if s.MaxRetries < 0 || s.MaxRetries > 3 {
		return fmt.Errorf("自动重试次数应为 0 至 3")
	}
	if s.RetryBaseSeconds < 60 || s.RetryBaseSeconds > 1800 {
		return fmt.Errorf("首次重试间隔应为 60 至 1800 秒")
	}
	if s.TaskTimeoutSeconds < 20 || s.TaskTimeoutSeconds > 600 {
		return fmt.Errorf("任务超时应为 20 至 600 秒")
	}
	if s.SiteGapSeconds < 0 || s.SiteGapSeconds > 300 {
		return fmt.Errorf("同站点间隔应为 0 至 300 秒")
	}
	if s.RetentionDays < 7 || s.RetentionDays > 3650 {
		return fmt.Errorf("历史保留应为 7 至 3650 天")
	}
	return nil
}
