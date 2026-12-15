import sys,subprocess,os
from playwright.sync_api import sync_playwright
hold,mode,out,port=sys.argv[1:5]; takes=sys.argv[5:]
p=subprocess.Popen(['./player',hold,mode,out,*takes],env={**os.environ,'PORT':port},stdout=subprocess.PIPE); p.stdout.readline()
import time; time.sleep(.3)
with sync_playwright() as pw:
    b=pw.chromium.launch(args=['--autoplay-policy=no-user-gesture-required','--disable-features=WebRtcHideLocalIpsWithMdns'])
    g=b.new_page(); g.on('console',lambda m:print(out,m.text)); g.on('pageerror',lambda e:print(out,'ERR',e)); g.goto(f'http://127.0.0.1:{port}/')
    g.wait_for_function("document.title=='done'",timeout=500000); b.close()
p.wait(timeout=10)
