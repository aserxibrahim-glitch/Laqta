package config

import (
	"os"
	"path/filepath"
	"strings"
)

// PortableData مجلد يقلب البرنامج لبورتبل إذا كان موجود جنب ملف التشغيل.
const PortableData = "LaqtaData"

// portableRoot مجلد البرنامج في وضع البورتبل، وفاضي في الوضع العادي.
var portableRoot = func() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	return findPortable(self)
}()

// البورتبل: اسم الملف فيه "portable"، أو مجلد LaqtaData موجود جنبه.
func findPortable(self string) string {
	dir := filepath.Dir(self)
	if strings.Contains(strings.ToLower(filepath.Base(self)), "portable") {
		return dir
	}
	if st, err := os.Stat(filepath.Join(dir, PortableData)); err == nil && st.IsDir() {
		return dir
	}
	return ""
}

// DataDir مجلد البيانات: جنب البرنامج في وضع البورتبل، وإلا المجلد المعتاد.
func DataDir(normal string) string {
	if portableRoot != "" {
		return filepath.Join(portableRoot, PortableData)
	}
	return normal
}

// المسارات داخل مجلد البرنامج تنحفظ نسبية، حتى ما تخرب لو انتقل المجلد أو تغيّر حرف الفلاش.
func storedPath(p string) string {
	if portableRoot == "" {
		return p
	}
	rel, err := filepath.Rel(portableRoot, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return p
	}
	return rel
}

func loadedPath(p string) string {
	if portableRoot == "" || p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(portableRoot, p)
}
