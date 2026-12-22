package directory

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	spaces      = regexp.MustCompile(`\s+`)
	letterDigit = regexp.MustCompile(`([^\d\s])(\d)`)
	// letterThenDigit only splits a word from its number ("أمن2"), not "17/404".
	letterThenDigit = regexp.MustCompile(`(\pL)(\d)`)
	// tatweel, bidi marks, zero-width chars, NBSP
	invisible = strings.NewReplacer("ـ", "", "\u200f", "", "\u200e", "", "\u200b", "",
		"\u200c", "", "\u200d", "", "\u202a", "", "\u202b", "", "\u202c", "", "\u00a0", " ")
)

// CleanText trims, collapses whitespace and removes tatweel / invisible marks.
func CleanText(s string) string {
	return strings.TrimSpace(spaces.ReplaceAllString(invisible.Replace(s), " "))
}

var folder = strings.NewReplacer("أ", "ا", "إ", "ا", "آ", "ا", "ٱ", "ا", "ة", "ه", "ى", "ي", "ؤ", "و", "ئ", "ي")

// Fold is the matching form of operator text: cleaned, ASCII digits, lower case,
// and the alef / ta marbuta / alef maqsura spellings merged ("أمن 2" = "امن 2").
func Fold(s string) string {
	return strings.ToLower(folder.Replace(letterThenDigit.ReplaceAllString(toASCIIDigits(CleanText(s)), "$1 $2")))
}

// CleanCode normalizes a call-sign: CleanText plus a space between a word and
// its number ("مالك2" → "مالك 2", "دعم1" → "دعم 1").
func CleanCode(s string) string {
	return letterDigit.ReplaceAllString(CleanText(s), "$1 $2")
}

// Phone problems shown to admins as "needs fix".
const (
	PhoneExcelMangled = "رقم تالف من Excel"
	PhoneBadLength    = "طول الرقم غير صحيح"
	PhonePlaceholder  = "رقم وهمي"
)

// CleanPhone returns local digits (e.g. 5XXXXXXXX, 920XXXXXX, 01XXXXXXXX) and a
// problem description when the number cannot be trusted.
func CleanPhone(raw string) (phone, problem string) {
	raw = CleanText(raw)
	if raw == "" {
		return "", ""
	}
	if strings.ContainsAny(raw, "Ee") && strings.Contains(raw, "+") {
		return raw, PhoneExcelMangled
	}
	d := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return '0' + (r - '0') // works for ASCII; Arabic-Indic handled below
		}
		return -1
	}, toASCIIDigits(raw))
	if strings.Trim(d, "0") == "" {
		return "", PhonePlaceholder
	}
	if strings.HasPrefix(d, "00966") {
		d = d[5:]
	} else if strings.HasPrefix(d, "966") && len(d) > 10 {
		d = d[3:]
	}
	switch {
	case len(d) == 9 && (d[0] == '5' || strings.HasPrefix(d, "92") || strings.HasPrefix(d, "80")):
		return d, ""
	case len(d) == 10 && strings.HasPrefix(d, "05"):
		return d[1:], ""
	case len(d) == 10 && strings.HasPrefix(d, "01"):
		return d, ""
	}
	return d, PhoneBadLength
}

func toASCIIDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		}
		return r
	}, s)
}
