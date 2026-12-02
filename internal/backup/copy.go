package backup

// copyScript copies one volume into another and proves it: the same files with the same contents, owners and modes.
const copyScript = `set -e
set -o pipefail
tar -C /from -cf - . | tar -C /to -xpf -
sum() { cd "$1" && { find . -type f -exec sha256sum {} +; find . -exec stat -c '%n|%u|%g|%a|%F' {} +; } | sort | sha256sum; }
a="$(sum /from)"
b="$(sum /to)"
[ "$a" = "$b" ] || { echo "the copy differs from the original" >&2; exit 1; }`

// CopyArgs is the helper that copies the volume from into the (new, empty) volume to.
func (e Engine) CopyArgs(from, to string) []string {
	return append(e.helper("CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER", "FSETID"),
		"-v", from+":/from:ro", "-v", to+":/to", e.Image, "sh", "-c", copyScript)
}
