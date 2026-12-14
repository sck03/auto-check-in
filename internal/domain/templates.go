package domain

import "slices"

type Protocol struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	BrowserOnly bool   `json:"browser_only"`
}

type Template struct {
	ID          string     `json:"id"`
	Description string     `json:"description"`
	Site        Site       `json:"site"`
	Schedule    Schedule   `json:"schedule"`
	Platform    string     `json:"platform"`
	Methods     []string   `json:"methods"`
	Protocols   []Protocol `json:"protocols"`
	Earliest    string     `json:"earliest,omitempty"`
}

var siteTemplates = buildTemplates()

// The catalog owns template names and defaults; callers receive value copies.
func (t Template) clone() Template {
	t.Methods = slices.Clone(t.Methods)
	t.Protocols = slices.Clone(t.Protocols)
	return t
}

func Templates() []Template {
	out := make([]Template, len(siteTemplates))
	for i, t := range siteTemplates {
		out[i] = t.clone()
	}
	return out
}

func TemplateByID(id string) (Template, bool) {
	if t := lookupTemplate(id); t != nil {
		return t.clone(), true
	}
	return Template{}, false
}

// Internal callers read the catalog directly without allocating slice copies.
func lookupTemplate(id string) *Template {
	for i := range siteTemplates {
		if siteTemplates[i].ID == id {
			return &siteTemplates[i]
		}
	}
	return nil
}

func (t *Template) protocol(id string) (Protocol, bool) {
	if t != nil {
		for _, p := range t.Protocols {
			if p.ID == id {
				return p, true
			}
		}
	}
	return Protocol{}, false
}

func (s Site) IsSub2API() bool {
	t := lookupTemplate(s.TemplateID)
	return t != nil && t.Platform == "sub2api"
}

// OAuth stays in its isolated browser, independent of the site's default.
func (s Site) ForAccount(method string) Site {
	if method == "github" || method == "linuxdo" {
		s.Transport = "browser"
	}
	return s
}

const SubUnits int64 = 1_000_000

func buildTemplates() []Template {
	base := Site{
		Name: "New API（通用）", Adapter: "newapi", Transport: "http", LoginPath: "/login", LoginAPIPath: "/api/user/login",
		CheckInPath: "/api/user/checkin", UserInfoPath: "/api/user/self",
		UserHeader: "New-Api-User", QuotaPerUnit: 500000, Unit: "USD",
		Selectors: Selectors{Username: `input[name="username"],input[name="email"],input[type="email"]`,
			Password: `input[type="password"]`, Submit: `button[type="submit"]`,
			GitHub:  `a[href*="/oauth/github"],button[data-provider="github"]`,
			LinuxDO: `a[href*="/oauth/linuxdo"],button[data-provider="linuxdo"]`},
	}
	any := base
	any.ID, any.Name, any.BaseURL, any.Adapter = "anyrouter", "AnyRouter", "https://anyrouter.top", "anyrouter"
	any.Transport = "browser"
	agent := base
	agent.ID, agent.Name, agent.BaseURL, agent.Adapter = "agentrouter", "AgentRouter", "https://agentrouter.org", "agentrouter"
	agent.Transport, agent.CheckInPath = "browser", ""
	mint := base
	mint.Name, mint.BaseURL, mint.Adapter = "薄荷 API", "https://up.x666.me", "x666"
	mint.Transport, mint.LoginPath, mint.LoginAPIPath = "browser", "/", "/api/auth/login"
	mint.CheckInPath, mint.UserInfoPath = "/api/checkin/spin", "/api/checkin/status"
	mint.QuotaPerUnit, mint.Unit = 500, "次"
	sub := base
	sub.Name, sub.Adapter = "Sub2API（通用）", "sub_user"
	sub.LoginAPIPath, sub.UserInfoPath = "/api/v1/auth/login", "/api/v1/auth/me"
	sub.CheckInPath, sub.UserHeader, sub.QuotaPerUnit = "/api/v1/user/checkin", "", SubUnits
	arcane := sub
	arcane.Name, arcane.BaseURL, arcane.Adapter = "ArcaneAI", "https://api.arcane-cloud.cn", "arcane"
	arcane.Transport, arcane.CheckInPath = "browser", "/custom/a0035d1c1431ce74"
	templates := []Template{
		{ID: "anyrouter", Description: "新版 AnyRouter 需要主动签到；复用登录会话，检查今日状态后提交签到，默认使用浏览器执行。", Site: any},
		{ID: "agentrouter", Description: "北京时间 08:00 后重新登录触发签到，使用密码或已授权的 OAuth 会话。", Site: agent},
		{ID: "newapi", Description: "适用于 WONG 等 New API 兼容站点；默认调用签到接口，也可选择网页按钮签到，自动识别常见签到按钮。", Site: base},
		{ID: "x666", Description: "在 up.x666.me 使用 LinuxDO 登录并保存会话；每天执行一次免费抽奖，奖励直接到账。", Site: mint},
		{ID: "sub2api", Platform: "sub2api", Site: sub, Description: "选择站点实际提供的签到协议。Linux.do 和 GitHub 账号自动使用浏览器。", Protocols: []Protocol{
			{"sub_user", "用户签到（星驰 API）", sub.CheckInPath, false},
			{"sub_redeem", "兑换签到（大肥鱼）", "/api/v1/redeem/checkin", false},
			{"sub_pro", "兑换签到（Sub2API Pro）", "/api/v1/redeem/checkin", false},
		}},
		{ID: "arcane", Platform: "sub2api", Site: arcane, Description: "在主站登录后，通过站点内嵌的签到页领取奖励。消费条件由站点决定。"},
	}
	for i := range templates {
		t := &templates[i]
		t.Site.TemplateID = t.ID
		t.Schedule = DefaultSchedule()
		if t.Platform == "" {
			t.Platform = "newapi"
		}
		t.Methods = []string{"cookie", "password", "linuxdo", "github"}
		switch t.ID {
		case "agentrouter":
			t.Methods = t.Methods[1:]
			t.Earliest = "08:00"
		case "anyrouter":
			t.Earliest = "08:00"
		case "x666":
			t.Platform = "mint"
			t.Methods = t.Methods[:1]
		case "sub2api", "arcane":
			t.Methods = []string{"linuxdo", "password", "github"}
		}
		if len(t.Protocols) == 0 {
			t.Protocols = []Protocol{{t.Site.Adapter, "接口签到", t.Site.CheckInPath, t.ID == "arcane"}}
		}
		if t.ID == "newapi" {
			t.Protocols = append(t.Protocols, Protocol{"browser", "网页按钮签到", "", true})
		}
	}
	return templates
}
