"""Generate Unicode word and name boundaries for the Blood privacy scanner.

Run python3 scripts/generate-scan-unicode.py > blood/scan_unicode.blood.
Read the same Unicode version as the Go filter in this checkout.
"""

from pathlib import Path
import re
import subprocess

root = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
tables = (root / "src/unicode/tables.go").read_text(encoding="utf-8")
version = re.search(r'const Version = "([0-9.]+)"', tables)[1]

# Reduce the Unicode categories to the two classes the scanner needs. Pack
# a start code point and flags into a single integer at each transition.
classes = bytearray(0x110000)
for category, flag in (("L", 3), ("M", 3), ("N", 1)):
    definition = tables.split(f"var _{category} = &RangeTable{{", 1)[1].split("\n}", 1)[0]
    for lo, hi, stride in re.findall(r"\{(0x[\da-f]+), (0x[\da-f]+), (\d+)\}", definition):
        for cp in range(int(lo, 16), int(hi, 16) + 1, int(stride)):
            classes[cp] = flag
assert classes[ord("A")] == classes[0x301] == classes[0x20000] == 3
assert classes[ord("1")] == 1
words = [(cp << 2) | flag for cp, flag in enumerate(classes) if not cp or classes[cp - 1] != flag]
print(f"""namespace bridge

// Unicode {version}, derived by scripts/generate-scan-unicode.py.
// The upper bits give the start of the range. Bit 0 marks a letter,
// mark or number and bit 1 marks just letters and combining marks.
priv const SCAN_RANGES: [u32; {len(words)}] = [""")
for i in range(0, len(words), 10):
    print("    " + ", ".join(hex(word) for word in words[i:i + 10]) + ",")
print("]")
