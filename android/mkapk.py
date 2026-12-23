"""Builds the unsigned WaveFlow APK (binary manifest + resource table written by hand).
usage: mkapk.py classes.dex icon.png out.apk versionCode versionName"""
import struct, sys, zipfile

def spool(strings):
    offs, data = [], b''
    for s in strings:
        offs.append(len(data))
        u = s.encode('utf-16-le')
        data += struct.pack('<H', len(s)) + u + b'\0\0'
    while len(data) % 4: data += b'\0'
    hdr = 28
    start = hdr + 4 * len(strings)
    body = b''.join(struct.pack('<I', o) for o in offs) + data
    return struct.pack('<HHIIIIII', 1, hdr, hdr + len(body), len(strings), 0, 0, start, 0) + body

ANDROID = 'http://schemas.android.com/apk/res/android'
IDS = {'label': 0x01010001, 'icon': 0x01010002, 'name': 0x01010003, 'exported': 0x01010010,
       'configChanges': 0x0101001f, 'minSdkVersion': 0x0101020c, 'versionCode': 0x0101021b,
       'versionName': 0x0101021c, 'targetSdkVersion': 0x01010270, 'usesCleartextTraffic': 0x010104ec,
       'screenOrientation': 0x0101001e, 'launchMode': 0x0101001d, 'scheme': 0x01010027, 'host': 0x01010028,
       'required': 0x0101028e, 'mimeType': 0x01010026, 'foregroundServiceType': 0x01010599, 'value': 0x01010024}
STR, REF, INT, HEX, BOOL = 0x03, 0x01, 0x10, 0x11, 0x12

def axml(tree):
    names = sorted({a[0] for el in walk(tree) for a in el[1] if a[0] in IDS}, key=lambda n: IDS[n])
    strings = list(names)
    def si(s):
        if s not in strings: strings.append(s)
        return strings.index(s)
    for el in walk(tree):
        si(el[0])
        for a in el[1]:
            si(a[0])
            if a[1] == STR: si(a[2])
    si('android'); si(ANDROID)
    nodes = []
    ns_android = si(ANDROID)
    nodes.append(struct.pack('<HHIIIII', 0x0100, 16, 24, 1, 0xFFFFFFFF, si('android'), ns_android))
    def emit(el):
        tag, attrs, kids = el
        attrs = sorted(attrs, key=lambda a: IDS.get(a[0], 0xFFFFFFFF) if a[0] in IDS else -1)
        body = b''
        for name, typ, val in attrs:
            ns = ns_android if name in IDS else 0xFFFFFFFF
            raw = si(val) if typ == STR else 0xFFFFFFFF
            data = si(val) if typ == STR else (0xFFFFFFFF if (typ == BOOL and val) else int(val))
            body += struct.pack('<IIIHBBI', ns, si(name), raw, 8, 0, typ, data)
        head = struct.pack('<IIIIHHHHHH', 1, 0xFFFFFFFF, 0xFFFFFFFF, si(tag), 20, 20, len(attrs), 0, 0, 0)
        chunk = head + body
        nodes.append(struct.pack('<HHI', 0x0102, 16, 8 + len(chunk)) + chunk)
        for k in kids: emit(k)
        nodes.append(struct.pack('<HHIIIII', 0x0103, 16, 24, 1, 0xFFFFFFFF, 0xFFFFFFFF, si(tag)))
    emit(tree)
    nodes.append(struct.pack('<HHIIIII', 0x0101, 16, 24, 1, 0xFFFFFFFF, si('android'), ns_android))
    pool = spool(strings)
    rmap = b''.join(struct.pack('<I', IDS[n]) for n in names)
    rmap = struct.pack('<HHI', 0x0180, 8, 8 + len(rmap)) + rmap
    body = pool + rmap + b''.join(nodes)
    return struct.pack('<HHI', 0x0003, 8, 8 + len(body)) + body

def walk(el):
    yield el
    for k in el[2]: yield from walk(k)

def arsc(paths):
    # one 'mipmap' type; entry i is 0x7f0100ii and points at paths[i]
    n = len(paths)
    gpool = spool(paths)
    tpool, kpool = spool(['mipmap']), spool(['ic_launcher', 'ic_stat'][:n])
    spec = struct.pack('<HHIBBHI', 0x0202, 16, 16 + 4 * n, 1, 0, 0, n) + b'\0' * (4 * n)
    config = struct.pack('<I', 64) + b'\0' * 60
    entries = b''.join(struct.pack('<HHI', 8, 0, i) + struct.pack('<HBBI', 8, 0, STR, i) for i in range(n))
    start = 84 + 4 * n
    thead = struct.pack('<HHIBBHII', 0x0201, 84, start + len(entries), 1, 0, 0, n, start) + config
    tchunk = thead + b''.join(struct.pack('<I', 16 * i) for i in range(n)) + entries
    name = 'app.uploadplanner'.encode('utf-16-le').ljust(256, b'\0')
    ph = 288
    pkg_body = tpool + kpool + spec + tchunk
    pkg = struct.pack('<HHII', 0x0200, ph, ph + len(pkg_body), 0x7f) + name + struct.pack('<IIIII', ph, 1, ph + len(tpool), 1, 0) + pkg_body
    body = gpool + pkg
    return struct.pack('<HHII', 0x0002, 12, 12 + len(body), 1) + body

def main():
    dex, icon, stat, out, vc, vn = sys.argv[1:7]
    assets = sys.argv[7] if len(sys.argv) > 7 else None
    man = ('manifest', [('package', STR, 'app.uploadplanner'), ('versionCode', INT, int(vc)), ('versionName', STR, vn)], [
        ('uses-sdk', [('minSdkVersion', INT, 26), ('targetSdkVersion', INT, 34)], []),
        ('uses-permission', [('name', STR, 'android.permission.INTERNET')], []),
        ('uses-permission', [('name', STR, 'android.permission.ACCESS_NETWORK_STATE')], []),
        ('uses-permission', [('name', STR, 'android.permission.POST_NOTIFICATIONS')], []),
        ('uses-permission', [('name', STR, 'android.permission.RECEIVE_BOOT_COMPLETED')], []),
        ('uses-permission', [('name', STR, 'android.permission.CAMERA')], []),
        ('uses-permission', [('name', STR, 'android.permission.RECORD_AUDIO')], []),
        ('uses-permission', [('name', STR, 'android.permission.MODIFY_AUDIO_SETTINGS')], []),
        ('uses-permission', [('name', STR, 'android.permission.FOREGROUND_SERVICE')], []),
        ('uses-permission', [('name', STR, 'android.permission.SCHEDULE_EXACT_ALARM')], []),
        ('uses-permission', [('name', STR, 'android.permission.REQUEST_IGNORE_BATTERY_OPTIMIZATIONS')], []),
        ('uses-permission', [('name', STR, 'android.permission.FOREGROUND_SERVICE_SPECIAL_USE')], []),
        ('uses-permission', [('name', STR, 'android.permission.REQUEST_INSTALL_PACKAGES')], []),
        ('uses-feature', [('name', STR, 'android.hardware.camera'), ('required', BOOL, False)], []),
        ('application', [('label', STR, 'WaveFlow'), ('icon', REF, 0x7f010000), ('usesCleartextTraffic', BOOL, False)], [
            ('activity', [('name', STR, 'app.uploadplanner.MainActivity'), ('exported', BOOL, True), ('configChanges', HEX, 0x04a0 | 0x0800 | 0x0100), ('launchMode', INT, 1)], [
                ('intent-filter', [], [
                    ('action', [('name', STR, 'android.intent.action.MAIN')], []),
                    ('category', [('name', STR, 'android.intent.category.LAUNCHER')], [])]),
                ('intent-filter', [], [
                    ('action', [('name', STR, 'android.intent.action.VIEW')], []),
                    ('category', [('name', STR, 'android.intent.category.DEFAULT')], []),
                    ('category', [('name', STR, 'android.intent.category.BROWSABLE')], []),
                    ('data', [('scheme', STR, 'uplanner'), ('host', STR, 'pair')], [])]),
                ('intent-filter', [], [
                    ('action', [('name', STR, 'android.intent.action.SEND')], []),
                    ('category', [('name', STR, 'android.intent.category.DEFAULT')], []),
                    ('data', [('mimeType', STR, 'text/plain')], [])])]),
            ('activity', [('name', STR, 'app.uploadplanner.ScanActivity'), ('exported', BOOL, False), ('screenOrientation', INT, 1)], []),
            ('service', [('name', STR, 'app.uploadplanner.PinService'), ('exported', BOOL, False), ('foregroundServiceType', HEX, 0x40000000)], [
                ('property', [('name', STR, 'android.app.PROPERTY_SPECIAL_USE_FGS_SUBTYPE'), ('value', STR, 'Shows today\'s upload progress, which the user pinned to their notifications')], [])]),
            ('receiver', [('name', STR, 'app.uploadplanner.Updater'), ('exported', BOOL, False)], []),
            ('receiver', [('name', STR, 'app.uploadplanner.Alarm'), ('exported', BOOL, True)], [
                ('intent-filter', [], [
                    ('action', [('name', STR, 'android.intent.action.BOOT_COMPLETED')], []),
                    ('action', [('name', STR, 'android.intent.action.MY_PACKAGE_REPLACED')], [])])])])])
    files = [('AndroidManifest.xml', axml(man), zipfile.ZIP_DEFLATED),
             ('classes.dex', open(dex, 'rb').read(), zipfile.ZIP_DEFLATED),
             ('resources.arsc', arsc(['res/mipmap/ic_launcher.png', 'res/mipmap/ic_stat.png']), zipfile.ZIP_STORED),
             ('res/mipmap/ic_launcher.png', open(icon, 'rb').read(), zipfile.ZIP_STORED),
             ('res/mipmap/ic_stat.png', open(stat, 'rb').read(), zipfile.ZIP_STORED)]
    if assets:
        import os
        for root, _, names in sorted(os.walk(assets)):
            for n in sorted(names):
                fp = os.path.join(root, n)
                rel = os.path.relpath(fp, assets).replace(os.sep, '/')
                files.append(('assets/' + rel, open(fp, 'rb').read(), zipfile.ZIP_STORED if n.endswith(('.png', '.woff2')) else zipfile.ZIP_DEFLATED))
    with zipfile.ZipFile(out, 'w') as z:
        for name, data, comp in files:
            zi = zipfile.ZipInfo(name, (2009, 1, 1, 0, 0, 0))
            zi.compress_type = comp
            if comp == zipfile.ZIP_STORED:
                off = z.fp.tell() + 30 + len(name.encode())
                pad = (-(off + 4)) % 4
                zi.extra = struct.pack('<HH', 0xD935, pad) + b'\0' * pad
            z.writestr(zi, data)

main()
