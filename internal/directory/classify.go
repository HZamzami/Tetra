package directory

import "strings"

// KnownStations are the responding parties used by incident codes.
var KnownStations = []string{
	"أمن", "عين", "إسناد", "دعم", "طاقة", "تقنية", "تصاريح", "نقل", "مباني",
	"محطة سلامة", "محطة تنسيق", "محطة تسليم", "محطة إسكان", "محطة مياه", "محطة جمرات",
}

// stationByPrefix maps a call-sign prefix to its home station.
var stationByPrefix = map[string]string{
	"سلامة": "محطة سلامة", "أمن": "أمن", "امن": "أمن", "عين": "عين", "تسليم": "محطة تسليم",
	"إسكان": "محطة إسكان", "اسكان": "محطة إسكان", "مياه": "محطة مياه", "جمرات": "محطة جمرات",
	"تنسيق": "محطة تنسيق", "دعم": "دعم", "اسناد": "إسناد", "إسناد": "إسناد", "مباني": "مباني",
	"طاقة": "طاقة", "نقل": "نقل", "تقنية": "تقنية", "تصاريح": "تصاريح",
	"محطة سلامة": "محطة سلامة", "محطة تنسيق": "محطة تنسيق", "محطة تسليم": "محطة تسليم",
	"محطة اسكان": "محطة إسكان", "محطة مياه": "محطة مياه",
}

var externalCodes = map[string]bool{
	"الادارة العامة للمرور": true, "القيادة والسيطرة": true, "وزارة الحج": true,
	"النقابة العامة للسيارات": true, "مديرية الدفاع المدني": true,
}

// Department aliases: contractor departments (no hamza) roll up to the Kidana
// department that supervises them.
var contractorDept = map[string]string{"ادارة المرافق": "إدارة المرافق", "ادارة المشاريع": "المشاريع"}

var deptAlias = map[string]string{
	"الصحة والسلامة": "الصحة والسلامة الأمن والبيئة",
	"عمليات كدانة":   "العمليات التشغيلية",
}

// Prefix of a call-sign: "سلامة 12" → "سلامة", "كدانة 1 مساند" → "كدانة".
func Prefix(code string) string {
	f := strings.Fields(code)
	var out []string
	for _, w := range f {
		if w[0] >= '0' && w[0] <= '9' {
			break
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

// Classify fills department/station/org fields consistently across the directory.
func Classify(cs []SeedContact) {
	deptByPrefix := map[string]string{}
	for i := range cs {
		c := &cs[i]
		c.OrgType = "internal"
		if a, ok := deptAlias[c.Department]; ok {
			c.Department = a
		}
		if parent, ok := contractorDept[c.Department]; ok {
			c.Department, c.OrgType, c.Organization = parent, "contractor", Prefix(c.Code)
		}
		if c.Department != "" {
			if _, seen := deptByPrefix[Prefix(c.Code)]; !seen {
				deptByPrefix[Prefix(c.Code)] = c.Department
			}
		}
	}
	for i := range cs {
		c := &cs[i]
		p := Prefix(c.Code)
		switch {
		case externalCodes[c.Code]:
			c.Department, c.OrgType = "جهات خارجية", "external"
		case strings.HasPrefix(c.Code, "محطة"):
			c.OrgType = "station"
			if c.Department == "" {
				c.Department = "العمليات التشغيلية"
			}
		case c.Department == "":
			c.Department = deptByPrefix[p]
		}
		if s, ok := stationByPrefix[p]; ok {
			c.Station = s
		} else if s, ok := stationByPrefix[c.Code]; ok {
			c.Station = s
		}
	}
}
