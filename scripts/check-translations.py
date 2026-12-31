"""Validate shipped language resources, including the offline comparison."""
import json
import re
import sys
import xml.etree.ElementTree as xml
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
WEB = ROOT / "web/src"
RES = ROOT / "android/app/src/main/res"
PROTOTYPE = ROOT / "prototype/reve-android"
QUANTITIES = {"zero", "one", "two", "few", "many", "other"}
SHARED_PHRASES = {"Agoda YCS", "Direct Reve", "Partner Central", "YYYY-MM-DD HH:MM"}
LITERAL_NAMES = ("Direct Reve", "Rêve Tropical", "Booking.com", "Beds24", "Agoda", "Agoda YCS",
                 "Airbnb", "Vrbo", "Expedia", "Partner Central", "report.html")


def load(path):
    return json.loads(path.read_text(encoding="utf8"))


def check_text(key, original, value):
    assert isinstance(value, str) and value.strip(' "'), f"{key} is empty"
    assert not re.search(r"[�⁇]|&(?:quot|lt|gt|amp);", value), (key, "broken text", value)
    # Single words can be identical across languages (e.g. "Photo" in French).
    tag = key[0]
    source = original.strip(' "')
    for brand in LITERAL_NAMES:
        if brand in source:
            assert brand in value, (key, "missing product name", brand)
    if tag != "en" and len(re.findall(r"[a-zA-Z]{2,}", source)) >= 2:
        shared = source in SHARED_PHRASES or (source == "via API" and tag in {"fr", "nl", "pt"})
        assert shared or value.strip(' "').casefold() != source.casefold(), (key, "unchanged English", source)
    pattern = r"\{\{[^{}]+\}\}|%\d+\$[sd]"
    expected = Counter(re.findall(pattern, original))
    found = Counter(re.findall(pattern, value))
    assert expected == found, (key, expected, found)
    if expected:
        remainder = re.sub(pattern, "", value).replace("%%", "")
        assert not re.search(r"\{\{|\}\}|%[\d$sd]", remainder), (key, value)


def android(directory):
    strings = {}
    for entry in xml.parse(RES / directory / "strings.xml").getroot():
        key = entry.attrib["name"]
        if entry.tag == "plurals":
            assert {child.attrib["quantity"] for child in entry} == QUANTITIES, key
            for child in entry:
                strings[key + "." + child.attrib["quantity"]] = child.text
        else:
            assert key not in strings, key
            strings[key] = entry.text
    return strings


languages = load(WEB / "i18n/locales.json")
assert len(languages) == 15
tags = xml.parse(RES / "xml/locales_config.xml").getroot()
assert [element.attrib["{http://schemas.android.com/apk/res/android}name"] for element in tags] == list(languages)
arrays = xml.parse(RES / "values/languages.xml")
for key, expected in [("language_tags", languages.keys()), ("language_names", languages.values())]:
    assert [item.text for item in arrays.findall(f"./string-array[@name='{key}']/item")] == list(expected)
go = (ROOT / "server/listing_translations.go").read_text()
assert re.findall('"([^"]+)"', next(line for line in go.splitlines() if line.startswith("var listingLanguages"))) == list(languages)

english = load(WEB / "i18n/catalog/en.json")
native = android("values")
system_keys = {item.text.removeprefix("@string/") for item in arrays.findall("./array[@name='system_messages']/item")}
system_messages = {native[key].strip('"') for key in system_keys}
model = (ROOT / "android/app/src/main/java/com/revellc/reve/WorkspaceModel.kt").read_text()
for notice in re.findall(r'"([A-Z][^"$\n]+[.!?])"', model):
    assert notice in system_messages, f"Missing Android workspace message: {notice}"
originals = {str(item["code"]): item for item in load(WEB / "rentals/portfolio.json")}
assert len(originals) == 18 and sum(len(p["description"]) for p in originals.values()) == 54
rentals = (WEB / "rentals/catalog.ts").read_text()
descriptions = re.findall(r'description: "([^"]+)"', rentals)
features = re.findall(r'amenities: (\[.+\])', rentals)
assert len(descriptions) == len(features) == 5
keys = set(english["public"]) | set(english["workspace"]) | set(english["feedback"])
# These messages arrive as API data and aren't checked by TypeScript's tr() keys.
server = ROOT / "server"
source = "\n".join(path.read_text() for path in server.rglob("*.go") if not path.name.endswith("_test.go"))
feedback = set(re.findall(r'(?:writeError\(\w+, [^,\n]+, |invalidBooking\()"([^"\n]+)"\)', source))
assert feedback and feedback <= keys, ("Missing API feedback", feedback - keys)
guides = "\n".join(path.read_text() for path in (server / "integration/channel").glob("*guide.go"))
host_features = {s for pair in re.findall(r'\{\d+, "([^"]+)", "([^"]+)"', guides) for s in pair}
host_features.update(re.findall(r'\.(?:Instruction|Name) = "([^"]+)"', guides))
assert host_features and host_features <= keys, ("Missing host guide text", host_features - keys)
cases = (ROOT / "server/guest_cases.go").read_text().split("var caseCategories = ")[1].split("\n}")[0]
categories = {s.replace("_", " ").capitalize() for s in re.findall(r'"([a-z_]+)"(?!:)', cases)}
stages = set(re.findall(r'\{"[a-z]+", "([A-Z][a-z ]+)"\}', (ROOT / "server/stay_workspace.go").read_text()))
assert categories and stages
for label in categories | stages:
    assert label in keys and label in system_messages, f"Missing stay label: {label}"
assert set(descriptions) <= keys and all(set(json.loads(items)) <= keys for items in features)
for unit in ("bedroom", "bath", "property", "guest", "night", "half bath", "parking space"):
    for form in QUANTITIES:
        assert "{{number}}" in english["public"][f"{unit} count_{form}"]
preview_keys = re.findall(r': "([^"]+)"', (PROTOTYPE / "guided.js").read_text().split("const titles = {")[1].split("};")[0])
preview_keys += ["Language", "Follow system language", "Favorites", "Use dark appearance",
                 "Use light appearance", "Move up", "Remove", "Add", "Configure with assistant"]
preview = {}
for tag, name in languages.items():
    bundle = load(WEB / f"i18n/catalog/{tag}.json")
    labels = {}
    for ns in ("public", "workspace", "feedback"):
        assert bundle[ns].keys() == english[ns].keys(), (tag, ns, bundle[ns].keys() ^ english[ns].keys())
        for key, value in bundle[ns].items():
            check_text((tag, ns, key), english[ns][key], value)
        labels.update(bundle[ns])
    preview[tag] = dict(name=name, **{key: labels[key] for key in preview_keys})
    assert bundle["sales"].keys() == originals.keys(), tag
    for code, item in bundle["sales"].items():
        source = originals[code]
        assert item["name"].strip() and len(item["amenities"]) == len(source["amenities"]), (tag, code)
        assert all(s.strip() for s in item["amenities"]), (tag, code)
        if tag not in ("en", "es"):
            for value, original in zip(item["amenities"], english["sales"][code]["amenities"]):
                check_text((tag, code, "amenity"), original, value)
        assert len(item["description"]) == len(source["description"]), (tag, code)
        if code in ("1021", "1014"):
            assert item["headline"].strip(), (tag, code)
        if tag == "es":
            assert all(item[k] == source[k] for k in ("name", "amenities", "description")), code
        for i, paragraph in enumerate(item["description"]):
            assert paragraph.strip(), (tag, code, i)
            if tag != "en":
                assert paragraph != english["sales"][code]["description"][i], (tag, code, i, "unchanged English")
            for price in re.findall(r"US\$\d+(?:,\d{3})*", source["description"][i]):
                assert price in paragraph, (tag, code, i, price)
            if tag != "es":
                original = english["sales"][code]["description"][i]
                numbers = r"\d+(?:\.\d+)?"
                required = Counter(re.findall(numbers, original.replace(",", ".")))
                actual = Counter(re.findall(numbers, paragraph.replace(",", ".")))
                assert not required - actual, (tag, code, i, required - actual)
                names = r"Villa Jambo|Villa Zaïa|Playa Las Ballenas|Playa La Bonita|Playa Cosón|Playa Punta Popy|Las Terrenas|Samaná"
                for place in re.findall(names, original):
                    assert place in paragraph, (tag, code, i, place)
    folder = "values" if tag == "en" else "values-" + ("b+" + tag.replace("-", "+") if "-" in tag else tag)
    translated = android(folder)
    assert translated.keys() == native.keys(), (tag, native.keys() ^ translated.keys())
    for key, value in translated.items():
        check_text((tag, key), native[key], value)

output = "// Generated by scripts/check-translations.py --update-preview\nconst previewLanguages = {\n"
output += "".join(f'  "{tag}": {json.dumps(entry, ensure_ascii=False)},\n' for tag, entry in preview.items()) + "};\n"
destination = PROTOTYPE / "languages.js"
if "--update-preview" in sys.argv:
    destination.write_text(output)
assert destination.read_text() == output, "Run scripts/check-translations.py --update-preview"
print(f"Validated {len(languages)} languages, {len(keys)} web keys, {len(native)} Android resources and 23 properties")
