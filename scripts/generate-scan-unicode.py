"""Generate Unicode word and name boundaries for the Blood privacy scanner.

Run python3 scripts/generate-scan-unicode.py > blood/scan_unicode.blood.
Use Python 3.12 for Unicode 15.0.0. Newer Python versions update the data.
"""

import unicodedata

version = unicodedata.unidata_version
flags = {"L": 3, "M": 3, "N": 1}
classes = bytearray(flags.get(unicodedata.category(chr(cp))[0], 0) for cp in range(0x110000))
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
