"""Generate the HTML5 named references accepted by the Blood email scanner.

Run python3 scripts/generate-scan-entities.py > blood/scan_entities.blood
Python ships the WHATWG character reference data as html.entities.html5.
"""

from collections import defaultdict
from html.entities import html5

buckets = defaultdict(list)
for name, text in sorted(html5.items()):
    # scan_named_entity accepts at most sixteen alphanumeric characters.
    # HTML text also accepts a legacy prefix of an unknown reference.
    # Go's html.UnescapeString omits the two references whose UTF-8
    # expansion would be longer than the original reference.
    if name not in ("nGt;", "nLt;") and len(name.removesuffix(";")) <= 16:
        codes = ",".join(f"{ord(char):x}" for char in text)
        buckets[name[0]].append(f"{name}:{codes}|")

print("""namespace bridge

// HTML5 character references. Regenerate with scripts/generate-scan-entities.py.
// Each |name:hex[,hex]| entry contains one or two Unicode scalar values.
priv fn scan_entity_bucket(first: u8) -> str {
    match first {""")
for initial, entries in sorted(buckets.items()):
    print(f"""        '{initial}' => "|{''.join(entries)}",""")
print("""        _ => ""
    }
}""")
