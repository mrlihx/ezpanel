package installscript

import _ "embed"

//go:embed install.sh
var Installer []byte
