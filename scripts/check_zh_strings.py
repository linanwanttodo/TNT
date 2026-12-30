import sys, xml.etree.ElementTree as ET
import pathlib
base = pathlib.Path(__file__).resolve().parent.parent / "app/androidApp/src/main/res"

def parse_strings(path):
    root = ET.parse(path).getroot()
    return {el.attrib["name"]: "".join(el.itertext()) for el in root if el.tag == "string"}

def parse_plurals(path):
    root = ET.parse(path).getroot()
    return {el.attrib["name"]: {i.attrib.get("quantity"): "".join(i.itertext()) for i in el}
            for el in root if el.tag == "plurals"}

en_s = parse_strings(f"{base}/values/strings.xml")
zh_s = parse_strings(f"{base}/values-zh-rCN/strings.xml")
en_p = parse_plurals(f"{base}/values/plurals.xml")
zh_p = parse_plurals(f"{base}/values-zh-rCN/plurals.xml")

missing_s = sorted(set(en_s) - set(zh_s))
extra_s = sorted(set(zh_s) - set(en_s))
missing_p = sorted(set(en_p) - set(zh_p))
extra_p = sorted(set(zh_p) - set(en_p))
same = sorted(k for k, v in zh_s.items() if v.strip() == en_s.get(k, "").strip())

print(f"strings: en={len(en_s)} zh={len(zh_s)} | missing={len(missing_s)} extra={len(extra_s)} identical={len(same)}")
print(f"plurals: en={len(en_p)} zh={len(zh_p)} | missing={len(missing_p)} extra={len(extra_p)}")
if missing_s: print("MISSING STRINGS:", missing_s)
if extra_s: print("EXTRA STRINGS:", extra_s)
if missing_p: print("MISSING PLURALS:", missing_p)
if extra_p: print("EXTRA PLURALS:", extra_p)
print("identical values (intentional symbols/brands/placeholders):", ", ".join(same))
sys.exit(1 if (missing_s or extra_s or missing_p or extra_p) else 0)
