import sys
import xml.etree.ElementTree as ET
from pathlib import Path
required={
"MainRelayWindowTest","MainSyncEventsTest","YeChatAppUpdateTest","YeChatAudioFramesTest",
"YeChatAudioHardwareTest","YeChatCallReconnectTest","YeChatEchoGuardTest","YeChatPcmPlaybackTest",
"YeChatProfileAddressTest","YeChatVoiceNoiseGateTest","YeChatVoicePlayoutTest",
"YeChatPublicIdPresentationTest","YeChatStoryPublicAddressTest"
}
results={}
for file in Path(sys.argv[1]).glob("TEST-*.xml"):
 root=ET.parse(file).getroot()
 name=root.get("name","").split(".")[-1]
 if name in required:
  cases=int(root.get("tests","0"));failures=int(root.get("failures","0"))+int(root.get("errors","0"))
  assert cases>0 and failures==0, f"{name}: {cases} tests, {failures} errors/failures"
  results[name]=cases
assert set(results)==required, f"Missing actual test reports: {sorted(required-set(results))}"
print("All required core tests executed:",sum(results.values()),"tests in",len(results),"classes")
