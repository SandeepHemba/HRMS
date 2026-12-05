package crypto

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// GST state / UT codes (first two GSTIN digits). 97 = Other Territory, 99 = Centre
// jurisdiction. Source: GST Common Portal state code master.
var gstStates = map[string]string{
	"01": "Jammu and Kashmir", "02": "Himachal Pradesh", "03": "Punjab", "04": "Chandigarh",
	"05": "Uttarakhand", "06": "Haryana", "07": "Delhi", "08": "Rajasthan", "09": "Uttar Pradesh",
	"10": "Bihar", "11": "Sikkim", "12": "Arunachal Pradesh", "13": "Nagaland", "14": "Manipur",
	"15": "Mizoram", "16": "Tripura", "17": "Meghalaya", "18": "Assam", "19": "West Bengal",
	"20": "Jharkhand", "21": "Odisha", "22": "Chhattisgarh", "23": "Madhya Pradesh", "24": "Gujarat",
	"26": "Dadra and Nagar Haveli and Daman and Diu", "27": "Maharashtra", "29": "Karnataka",
	"30": "Goa", "31": "Lakshadweep", "32": "Kerala", "33": "Tamil Nadu", "34": "Puducherry",
	"35": "Andaman and Nicobar Islands", "36": "Telangana", "37": "Andhra Pradesh", "38": "Ladakh",
	"97": "Other Territory", "99": "Centre Jurisdiction",
}

const gstinCharset = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

var (
	gstinPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	panPattern   = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)

	ErrGSTINFormat   = errors.New("gstin: must be 15 characters in the form 22AAAAA0000A1Z5")
	ErrGSTINState    = errors.New("gstin: unknown state code")
	ErrGSTINPAN      = errors.New("gstin: embedded PAN is malformed")
	ErrGSTINChecksum = errors.New("gstin: checksum digit does not match")
)

// GSTIN is a validated GST identification number with its derived parts.
type GSTIN struct {
	Number    string // normalised, upper-case
	StateCode string // chars 1-2
	StateName string
	PAN       string // chars 3-12
}

// ParseGSTIN normalises and fully validates a GSTIN: pattern, state code, PAN
// structure and the mod-36 check character (position 15).
func ParseGSTIN(raw string) (GSTIN, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if !gstinPattern.MatchString(s) {
		return GSTIN{}, ErrGSTINFormat
	}
	name, ok := gstStates[s[:2]]
	if !ok {
		return GSTIN{}, ErrGSTINState
	}
	pan := s[2:12]
	if !panPattern.MatchString(pan) {
		return GSTIN{}, ErrGSTINPAN
	}
	want, err := gstinCheckChar(s[:14])
	if err != nil {
		return GSTIN{}, err
	}
	if s[14] != want {
		return GSTIN{}, ErrGSTINChecksum
	}
	return GSTIN{Number: s, StateCode: s[:2], StateName: name, PAN: pan}, nil
}

// gstinCheckChar computes the mod-36 check character of the first 14 characters.
func gstinCheckChar(first14 string) (byte, error) {
	if len(first14) != 14 {
		return 0, fmt.Errorf("gstin: need 14 characters, got %d", len(first14))
	}
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(gstinCharset, first14[i])
		if v < 0 {
			return 0, ErrGSTINFormat
		}
		if i%2 == 1 {
			v *= 2
		}
		sum += v/36 + v%36
	}
	return gstinCharset[(36-sum%36)%36], nil
}

// ValidPAN reports whether s is a structurally valid PAN.
func ValidPAN(s string) bool { return panPattern.MatchString(s) }

// StateName returns the state/UT name for a two-digit GST state code.
func StateName(code string) (string, bool) {
	n, ok := gstStates[code]
	return n, ok
}
