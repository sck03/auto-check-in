package domain

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// Match the browser's non-transitional domain mapping, including hosts with
// underscores. URL parsing separately rejects forbidden host characters.
var browserIDNA = idna.New(idna.MapForLookup(), idna.StrictDomainName(false), idna.CheckHyphens(false), idna.BidiRule())

// CanonicalOrigin also normalizes legacy localStorage keys when they are read.
// Invalid values are left untouched rather than changing their meaning.
func CanonicalOrigin(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/") {
		return origin
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if (u.Scheme != "http" && u.Scheme != "https") || canonicalHost(u) != nil {
		return origin
	}
	u.Path, u.RawPath = "", ""
	return u.String()
}

func canonicalHost(u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return fmt.Errorf("主机不能为空")
	}
	if strings.Contains(host, ":") || strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.Is6() || ip.Zone() != "" || !strings.HasPrefix(u.Host, "[") {
			return fmt.Errorf("IPv6 地址必须使用方括号且不能包含区域标识")
		}
		if ip.Is4In6() {
			v := ip.As16()
			host = fmt.Sprintf("[::ffff:%x:%x]", uint16(v[12])<<8|uint16(v[13]), uint16(v[14])<<8|uint16(v[15]))
		} else {
			host = "[" + ip.String() + "]"
		}
	} else {
		ascii, err := browserIDNA.ToASCII(host)
		if err != nil || ascii == "" || strings.ContainsAny(ascii, "\x00\t\r\n #%/:<>?@[\\]^|") {
			return fmt.Errorf("无法识别域名")
		}
		host = strings.ToLower(ascii)
		if ipv4, numeric, err := browserIPv4(host); numeric {
			if err != nil {
				return err
			}
			host = ipv4
		}
	}
	if port := u.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return fmt.Errorf("端口应为 0 至 65535")
		}
		if !(u.Scheme == "https" && number == 443 || u.Scheme == "http" && number == 80) {
			host += ":" + strconv.FormatUint(number, 10)
		}
	}
	u.Host = host
	return nil
}

// WHATWG special URLs permit short, octal and hexadecimal IPv4 forms. A host
// ending in a number must parse as IPv4; treating it as a DNS name would produce
// a different origin from Chromium.
func browserIPv4(host string) (string, bool, error) {
	parts := strings.Split(strings.TrimSuffix(host, "."), ".")
	last := parts[len(parts)-1]
	numeric := last != "" && strings.IndexFunc(last, func(r rune) bool { return r < '0' || r > '9' }) < 0
	if strings.HasPrefix(last, "0x") && strings.IndexFunc(last[2:], func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f')
	}) < 0 {
		numeric = true
	}
	if !numeric {
		return "", false, nil
	}
	invalid := fmt.Errorf("IPv4 地址无效")
	if len(parts) > 4 {
		return "", true, invalid
	}
	var address uint64
	for i, part := range parts {
		number, err := ipv4Number(part)
		if err != nil {
			return "", true, invalid
		}
		if i == len(parts)-1 {
			if number >= uint64(1)<<(8*(5-len(parts))) {
				return "", true, invalid
			}
			address += number
		} else {
			if number > 255 {
				return "", true, invalid
			}
			address += number << (8 * (3 - i))
		}
	}
	ip := netip.AddrFrom4([4]byte{byte(address >> 24), byte(address >> 16), byte(address >> 8), byte(address)})
	return ip.String(), true, nil
}

func ipv4Number(part string) (uint64, error) {
	if strings.HasPrefix(part, "+") || strings.HasPrefix(part, "-") {
		return 0, fmt.Errorf("IPv4 数字无效")
	}
	base := 10
	if strings.HasPrefix(part, "0x") {
		base, part = 16, part[2:]
	} else if len(part) > 1 && part[0] == '0' {
		base, part = 8, part[1:]
	}
	if part == "" && base != 10 {
		return 0, nil
	}
	return strconv.ParseUint(part, base, 64)
}
