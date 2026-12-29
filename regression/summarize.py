import collections
import json
import os
import pathlib
import sys
import xml.etree.ElementTree as ET

root = pathlib.Path(sys.argv[1])
baseline = json.loads(pathlib.Path(sys.argv[2]).read_text())
known = {(r['class'],r['test']):r['reason'] for r in baseline['known_failures']}
results = {}
for path in root.rglob('TEST-*.xml'):
    if 'test-results' not in path.parts:
        continue
    for case in ET.parse(path).iter('testcase'):
        key = (case.attrib['classname'],case.attrib['name'])
        status = 'fail' if case.find('failure') is not None or case.find('error') is not None else 'skip' if case.find('skipped') is not None else 'pass'
        if key not in results or status == 'fail':
            results[key] = status
counts = collections.Counter(results.values())
failed = {k for k,v in results.items() if v == 'fail'}
new = sorted(failed - known.keys())
old = sorted(failed & known.keys())
missing = sorted(known.keys()-results.keys())
resolved = sorted(k for k in known if results.get(k) == 'pass')
summary = [f"Unique tests: {len(results)}; passed: {counts['pass']}; failed: {counts['fail']}; skipped: {counts['skip']}.", f"New failures: {len(new)}; known failing assertions: {len(old)}; now passing known assertions: {len(resolved)}; absent known assertions: {len(missing)}."]
summary += [f"NEW FAILURE: {c} :: {n}" for c,n in new]
summary += [f"KNOWN FAILURE: {c} :: {n} — {known[(c,n)]}" for c,n in old]
summary += [f"KNOWN TEST NOT EXECUTED: {c} :: {n}" for c,n in missing]
if len(results)<baseline['minimum_unique_tests']:
    summary.append(f"INCOMPLETE: expected at least {baseline['minimum_unique_tests']} unique tests.")
text='\n'.join(summary)+'\n'
print(text)
if os.environ.get('GITHUB_STEP_SUMMARY'):
    with open(os.environ['GITHUB_STEP_SUMMARY'],'a') as f:
        f.write('## Functional regression (raw failures remain failures)\n\n'+text.replace('\n','\n\n'))
pathlib.Path('regression-summary.txt').write_text(text)
if new or missing or len(results)<baseline['minimum_unique_tests']:
    raise SystemExit(2)
