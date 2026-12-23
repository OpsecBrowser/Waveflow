package app.uploadplanner;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.NotificationManager;
import android.content.Context;
import android.content.DialogInterface;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.net.Uri;
import android.net.http.SslCertificate;
import android.net.http.SslError;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.Window;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.PermissionRequest;
import android.util.Base64;
import java.io.OutputStream;
import android.webkit.SslErrorHandler;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebStorage;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;
import java.io.ByteArrayInputStream;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import org.json.JSONObject;

/** WaveFlow from your PC in its own app window, over an encrypted connection. */
public class MainActivity extends Activity {
    private WebView web;
    private SharedPreferences prefs;
    private ValueCallback<Uri[]> fileCb;
    private boolean dialogUp = false, loadedOnce = false, offline = false;
    private String host = null;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private static final int PICK = 7, SCAN = 8, SAVE = 9;
    private byte[] saveBytes;
    private PermissionRequest micReq;

    void askNotif() {
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission("android.permission.POST_NOTIFICATIONS") != 0)
            requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"}, 1);
    }

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        requestWindowFeature(Window.FEATURE_NO_TITLE);
        getWindow().setStatusBarColor(Color.parseColor("#120d18"));
        getWindow().setNavigationBarColor(Color.parseColor("#120d18"));
        prefs = Notifier.prefs(this);
        Notifier.channels(this);
        Notifier.schedule(this);
        if (prefs.getBoolean("notif", true)) askNotif();
        web = new WebView(this);
        web.setBackgroundColor(Color.parseColor("#120d18"));
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setCacheMode(WebSettings.LOAD_DEFAULT);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        web.addJavascriptInterface(new Bridge(), "Android");
        web.setWebViewClient(new WebViewClient() {
            @Override
            public void onReceivedSslError(WebView v, SslErrorHandler h, SslError err) {
                // Only your own PC's certificate is accepted; anything else is refused.
                String pin = prefs.getString("pin", null);
                String fp = fingerprint(err.getCertificate());
                if (pin != null && pin.equals(fp)) h.proceed(); else h.cancel();
            }
            @Override
            public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) {
                Uri u = r.getUrl();
                if (isLocal(u)) return asset(u);
                String path = u.getPath();
                if (host != null && "GET".equals(r.getMethod()) && path != null && !path.startsWith("/api/")
                        && Net.base(host).equals(u.getScheme() + "://" + u.getAuthority())) return asset(u);
                return null;
            }
            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                Uri u = r.getUrl();
                if (isLocal(u)) return false;
                if (host != null && Net.base(host).equals(u.getScheme() + "://" + u.getAuthority())) return false;
                try { startActivity(new Intent(Intent.ACTION_VIEW, u)); } catch (Exception e) { }
                return true;
            }
            @Override
            public void onReceivedHttpError(WebView v, WebResourceRequest req, WebResourceResponse res) {
                // The PC made a new pairing code ("Log out all phones"), so this phone's key no longer works.
                if (req.isForMainFrame() && !isLocal(req.getUrl()) && res.getStatusCode() == 401) logout("Your PC logged this phone out.");
            }
            @Override
            public void onPageFinished(WebView v, String url) { if (url.startsWith("https://") && !url.startsWith(LOCAL)) loadedOnce = true; }
            @Override
            public void onReceivedError(WebView v, WebResourceRequest req, WebResourceError err) {
                if (!req.isForMainFrame() || isLocal(req.getUrl())) return;
                if (!offline && host != null) {
                    // PC unreachable: open the copy saved on this phone. Changes sync once the PC is back.
                    offline = true;
                    v.getSettings().setCacheMode(WebSettings.LOAD_CACHE_ELSE_NETWORK);
                    v.loadUrl(Net.base(host) + "/");
                    return;
                }
                host = null;
                offline = false;
                connect(false);
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> cb, FileChooserParams p) {
                if (fileCb != null) fileCb.onReceiveValue(null);
                fileCb = cb;
                boolean img = false;
                for (String t : p.getAcceptTypes()) if (t != null && t.startsWith("image")) img = true;
                Intent i = new Intent(Intent.ACTION_GET_CONTENT).addCategory(Intent.CATEGORY_OPENABLE).setType(img ? "image/*" : "*/*");
                try { startActivityForResult(Intent.createChooser(i, img ? "Channel picture" : "Pick a WaveFlow backup"), PICK); }
                catch (Exception e) { fileCb = null; return false; }
                return true;
            }

            @Override
            public void onPermissionRequest(final PermissionRequest req) {
                ui.post(new Runnable() { public void run() {
                    boolean mic = false;
                    for (String r : req.getResources()) if (PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(r)) mic = true;
                    if (!mic) { req.deny(); return; }
                    if (checkSelfPermission("android.permission.RECORD_AUDIO") == 0) req.grant(new String[]{PermissionRequest.RESOURCE_AUDIO_CAPTURE});
                    else { micReq = req; requestPermissions(new String[]{"android.permission.RECORD_AUDIO"}, 3); }
                } });
            }
        });
        setContentView(web);
        takeShare(getIntent());
        if (handleLink(getIntent())) return;
        String mode = prefs.getString("mode", prefs.getString("pin", null) != null ? "pc" : null);
        if ("solo".equals(mode)) loadSolo();
        else if (prefs.getString("pin", null) == null) askSetup(null);
        else if (prefs.getString("lastHost", null) != null) {
            host = prefs.getString("lastHost", null);
            load();
            connect(true);
        }
        else connect(false);
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        if (takeShare(i)) { web.evaluateJavascript("window.wfShare&&wfShare()", null); return; }
        handleLink(i);
    }

    private String shared;

    private boolean takeShare(Intent i) {
        if (i == null || !Intent.ACTION_SEND.equals(i.getAction())) return false;
        String t = i.getStringExtra(Intent.EXTRA_TEXT);
        if (t == null) return false;
        String sub = i.getStringExtra(Intent.EXTRA_SUBJECT);
        shared = (sub != null && !t.contains(sub) ? sub + "\n" : "") + t;
        return true;
    }

    /** uplanner://pair?h=home,ips&t=tailscale,ips&p=8789&k=CODE (from the QR code on the PC). */
    private boolean handleLink(Intent i) {
        Uri u = i == null ? null : i.getData();
        if (u == null) {
            String l = i == null ? null : i.getStringExtra("link");
            if (l == null) return false;
            u = Uri.parse(l);
        }
        if (!"uplanner".equals(u.getScheme()) || !"pair".equals(u.getHost())) return false;
        String port = u.getQueryParameter("p");
        java.util.List<String> hs = new java.util.ArrayList<>();
        for (String q : new String[]{"h", "t"}) {
            String v = u.getQueryParameter(q);
            if (v == null) continue;
            for (String h : v.split(",")) {
                h = clean(h);
                if (h.isEmpty()) continue;
                if (port != null && !port.equals(String.valueOf(Net.PORT)) && h.indexOf(':') < 0) h = h + ":" + port;
                hs.add(h);
            }
        }
        String k = u.getQueryParameter("k");
        if (hs.isEmpty() || k == null) {
            askSetup("That QR code doesn't have a Wi-Fi or Tailscale address in it. Connect your PC to Wi-Fi or turn on Tailscale, then open Phone and PC again.");
            return true;
        }
        pair(hs, k);
        return true;
    }

    private void scan() {
        if (checkSelfPermission("android.permission.CAMERA") != 0) {
            requestPermissions(new String[]{"android.permission.CAMERA"}, 2);
            return;
        }
        startActivityForResult(new Intent(this, ScanActivity.class), SCAN);
    }

    static String fingerprint(SslCertificate sc) {
        try {
            X509Certificate x;
            if (Build.VERSION.SDK_INT >= 29) x = sc.getX509Certificate();
            else {
                byte[] der = SslCertificate.saveState(sc).getByteArray("x509-certificate");
                x = (X509Certificate) CertificateFactory.getInstance("X.509").generateCertificate(new ByteArrayInputStream(der));
            }
            return Net.hex(Net.sha256(x.getEncoded()));
        } catch (Exception e) { return null; }
    }

    private String[] hosts() {
        String h = prefs.getString("hosts", "");
        return h.isEmpty() ? new String[0] : h.split(",");
    }

    /** Uses home Wi-Fi when it's reachable, otherwise Tailscale. */
    private String waitMsg = null;
    private boolean resumed = false;
    private int attempt = 0;
    private final Runnable autoRetry = new Runnable() {
        public void run() { if (resumed && host == null && onWaitPage()) connect(false); }
    };

    private boolean onWaitPage() { String u = web.getUrl(); return u != null && u.startsWith(LOCAL + "login.html") && u.contains("s=wait"); }

    /** Uses home Wi-Fi when it's reachable, otherwise Tailscale. Keeps trying by itself if the PC isn't up yet. */
    private void connect(final boolean quiet) {
        final String pin = prefs.getString("pin", null), key = prefs.getString("key", null);
        final String[] hs = hosts();
        if (!quiet) {
            ui.removeCallbacks(autoRetry);
            waitMsg = null;
            if (!onWaitPage()) loadLogin("wait", null);
            else web.evaluateJavascript("window.waitTry&&waitTry()", null);
        }
        final int[] timeouts = quiet ? new int[]{2500} : new int[]{2500, 4500, 8000};
        new Thread(new Runnable() {
            public void run() {
                String found = null;
                for (int r = 0; r < timeouts.length && found == null; r++) {
                    for (String h : hs) {
                        try { Net.get(h, "/api/version", pin, key, timeouts[r]); found = h; break; } catch (Exception e) { }
                    }
                    if (found == null && r < timeouts.length - 1) try { Thread.sleep(700); } catch (InterruptedException e) { }
                }
                final String f = found;
                ui.post(new Runnable() {
                    public void run() {
                        if (f == null) {
                            if (quiet) return;
                            attempt++;
                            int secs = Math.min(30, 5 * attempt);
                            waitMsg = "Can't reach your PC right now. Make sure WaveFlow is open on it and you're on the same Wi-Fi, or Tailscale is on.";
                            web.evaluateJavascript("window.waitFail&&waitFail(" + JSONObject.quote(waitMsg) + "," + secs + ")", null);
                            ui.postDelayed(autoRetry, secs * 1000L);
                            return;
                        }
                        attempt = 0;
                        waitMsg = null;
                        if (quiet && f.equals(host)) {
                            web.evaluateJavascript("window.dispatchEvent(new Event('focus'))", null);
                            return;
                        }
                        if (quiet && hs.length > 1) Toast.makeText(MainActivity.this, f.startsWith("100.") || f.contains(".ts.net") ? "Synced through Tailscale" : "Synced over home Wi-Fi", Toast.LENGTH_SHORT).show();
                        host = f;
                        prefs.edit().putString("lastHost", f).apply();
                        offline = false;
                        web.getSettings().setCacheMode(WebSettings.LOAD_DEFAULT);
                        load();
                    }
                });
            }
        }).start();
    }

    /** Opens the copy of WaveFlow saved from the last visit, while the PC is away. */
    private void openSaved() {
        String[] hs = hosts();
        if (hs.length == 0) return;
        ui.removeCallbacks(autoRetry);
        host = prefs.getString("lastHost", hs[0]);
        offline = true;
        web.getSettings().setCacheMode(WebSettings.LOAD_CACHE_ELSE_NETWORK);
        load();
    }

    private void load() {
        String base = Net.base(host);
        CookieManager cm = CookieManager.getInstance();
        cm.setAcceptCookie(true);
        cm.setCookie(base, "pk=" + prefs.getString("key", "") + "; Secure; Path=/; SameSite=Strict");
        cm.flush();
        web.loadUrl(base + "/");
    }

    static final String LOCAL_HOST = "appassets.androidplatform.net", LOCAL = "https://" + LOCAL_HOST + "/";

    /** The themed sign-in screen that ships inside the app. step is "pc" to go straight to the PC form. */
    private void askSetup(String problem) { loadLogin(problem == null ? null : "pc", problem); }

    private void loadLogin(String step, String problem) {
        String cur = web.getUrl();
        if (problem != null && cur != null && cur.startsWith(LOCAL + "login.html")) {
            web.evaluateJavascript("window.showErr(" + JSONObject.quote(problem) + ")", null);
            return;
        }
        host = null;
        offline = false;
        Uri.Builder u = Uri.parse(LOCAL + "login.html").buildUpon();
        if (step != null) u.appendQueryParameter("s", step);
        if (problem != null) u.appendQueryParameter("m", problem);
        web.getSettings().setCacheMode(WebSettings.LOAD_DEFAULT);
        web.loadUrl(u.build().toString());
    }

    private void loadSolo() {
        host = null;
        offline = false;
        web.loadUrl(LOCAL + "index.html");
    }

    /** Serves the copy of WaveFlow that ships inside the app (standalone mode and the sign-in screen). */
    private WebResourceResponse asset(Uri u) {
        String path = u.getPath() == null || u.getPath().equals("/") ? "/index.html" : u.getPath();
        if (path.contains("..")) return null;
        String ext = path.substring(path.lastIndexOf('.') + 1).toLowerCase(java.util.Locale.US);
        String mime = ext.equals("html") ? "text/html" : ext.equals("js") ? "text/javascript" : ext.equals("css") ? "text/css"
                : ext.equals("png") ? "image/png" : ext.equals("svg") ? "image/svg+xml" : ext.equals("woff2") ? "font/woff2"
                : ext.equals("json") ? "application/json" : "application/octet-stream";
        java.util.Map<String, String> h = new java.util.HashMap<>();
        h.put("Cache-Control", "no-cache");
        h.put("Access-Control-Allow-Origin", LOCAL.substring(0, LOCAL.length() - 1));
        try {
            return new WebResourceResponse(mime, mime.startsWith("text/") ? "utf-8" : null, 200, "OK", h, getAssets().open("web" + path));
        } catch (java.io.IOException e) {
            return new WebResourceResponse("text/plain", "utf-8", 404, "Not found", h, new ByteArrayInputStream(new byte[0]));
        }
    }

    private boolean isLocal(Uri u) { return u != null && LOCAL_HOST.equals(u.getHost()); }

    private static String clean(String h) { return h.trim().replaceFirst("^https?://", "").replaceAll("/.*$", ""); }

    private void pair(final java.util.List<String> hosts, final String rawCode) {
        final String key = Net.cleanKey(rawCode.isEmpty() ? prefs.getString("key", "") : rawCode);
        if (hosts.isEmpty() || key.length() != 12) { askSetup("Fill in an address and the 12-character pairing code, or scan the QR code."); return; }
        Toast.makeText(this, "Connecting securely…", Toast.LENGTH_SHORT).show();
        new Thread(new Runnable() {
            public void run() {
                String pin = null, msg = null;
                for (String h : hosts) {
                    try {
                        pin = Net.pair(h, key);
                        if (pin == null) { msg = "That pairing code doesn't match your PC. Check it under Settings, Phone and PC."; break; }
                        break;
                    } catch (Exception e) { msg = "Can't reach your PC at " + h + "."; }
                }
                final String fp = pin, m = msg;
                ui.post(new Runnable() {
                    public void run() {
                        if (fp == null) { askSetup(m); return; }
                        String hs = android.text.TextUtils.join(",", hosts);
                        prefs.edit().putString("pin", fp).putString("key", key).putString("hosts", hs).putString("mode", "pc").apply();
                        Toast.makeText(MainActivity.this, "Paired with your PC", Toast.LENGTH_SHORT).show();
                        connect(false);
                    }
                });
            }
        }).start();
    }

    /** What WaveFlow page can ask of the phone. */
    final class Bridge {
        @JavascriptInterface public void status(String json) {
            try {
                JSONObject o = new JSONObject(json);
                prefs.edit().putString("status", o.toString()).apply();
                Notifier.posts(MainActivity.this, o.optJSONArray("posts"));
            } catch (Exception e) { return; }
            ui.post(new Runnable() { public void run() { Notifier.check(MainActivity.this); Notifier.scheduleNext(MainActivity.this); } });
        }
        @JavascriptInterface public void testNotif() {
            ui.post(new Runnable() { public void run() {
                askNotif();
                Notifier.alert(MainActivity.this, Notifier.ID_REM, "Reminders are working", "This is how WaveFlow will nudge you when uploads are still left.");
            } });
        }
        @JavascriptInterface public String devInfo() {
            JSONObject o = new JSONObject();
            try {
                o.put("ver", getPackageManager().getPackageInfo(getPackageName(), 0).versionName);
                o.put("log", prefs.getString("dlog", ""));
                o.put("next", prefs.getLong("nextRem", 0));
                o.put("pull", prefs.getLong("lastPull", 0));
                o.put("notif", prefs.getBoolean("notif", true));
                o.put("notifOk", getSystemService(NotificationManager.class).areNotificationsEnabled());
                o.put("exactOk", Notifier.exactOk(MainActivity.this));
                o.put("battOk", ((android.os.PowerManager) getSystemService(POWER_SERVICE)).isIgnoringBatteryOptimizations(getPackageName()));
                JSONObject st = new JSONObject(prefs.getString("status", "{}"));
                o.put("date", st.optString("date"));
                o.put("rem", st.optJSONObject("rem"));
                o.put("ci", st.optJSONArray("ci"));
                o.put("host", host == null ? "" : host);
            } catch (Exception e) { }
            return o.toString();
        }
        @JavascriptInterface public void devAction(final String a) {
            final Context app = getApplicationContext();
            new Thread(new Runnable() { public void run() {
                if ("refresh".equals(a)) { Alarm.refresh(app); Notifier.log(app, "Pulled progress from the PC"); }
                ui.post(new Runnable() { public void run() {
                    if ("rem".equals(a)) Notifier.check(app, true);
                    else if ("ci".equals(a)) Notifier.alert(app, Notifier.ID_CI, "Quick check-in", "What are you doing right now? Answer two quick questions and WaveFlow will find you a time to make videos.");
                    else if ("resched".equals(a)) Notifier.schedule(app);
                    else if ("clear".equals(a)) prefs.edit().remove("dlog").remove("remSent").remove("ciSent").apply();
                    else if ("refresh".equals(a)) Notifier.check(app);
                } });
            } }).start();
        }
        @JavascriptInterface public void fixNotif(final String what) {
            ui.post(new Runnable() { public void run() {
                try {
                    Intent i;
                    if ("perm".equals(what)) i = new Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, getPackageName());
                    else if ("exact".equals(what)) i = new Intent(android.provider.Settings.ACTION_REQUEST_SCHEDULE_EXACT_ALARM, Uri.parse("package:" + getPackageName()));
                    else i = new Intent(android.provider.Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + getPackageName()));
                    startActivity(i);
                } catch (Exception e) {
                    try { startActivity(new Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + getPackageName()))); } catch (Exception e2) { }
                }
            } });
        }
        @JavascriptInterface public void shareText(final String t) {
            ui.post(new Runnable() { public void run() {
                try { startActivity(Intent.createChooser(new Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, t), "Send your update")); } catch (Exception e) { }
            } });
        }
        @JavascriptInterface public String shared() { String s = shared; shared = null; return s; }
        @JavascriptInterface public String prefs() {
            JSONObject o = new JSONObject();
            try {
                o.put("notif", prefs.getBoolean("notif", true));
                o.put("notifOk", getSystemService(NotificationManager.class).areNotificationsEnabled());
                o.put("exactOk", Notifier.exactOk(MainActivity.this));
                o.put("battOk", ((android.os.PowerManager) getSystemService(POWER_SERVICE)).isIgnoringBatteryOptimizations(getPackageName()));
                o.put("pinned", prefs.getBoolean("pinned", false));
                o.put("player", prefs.getBoolean("player", false));
                o.put("asked", prefs.getBoolean("asked", false));
                o.put("host", host == null ? "" : host + (offline ? " (offline copy)" : ""));
                o.put("hosts", "Saved: " + prefs.getString("hosts", "").replace(",", " and "));
            } catch (Exception e) { }
            return o.toString();
        }
        @JavascriptInterface public void setNotify(boolean on) { setFlag("notif", on); }
        @JavascriptInterface public void setPinned(final boolean on) { setFlag("pinned", on); }
        @JavascriptInterface public void setPlayer(final boolean on) { prefs.edit().putBoolean("player", on).putBoolean("pinned", true).apply(); setFlag("pinned", true); }
        @JavascriptInterface public void setup() { ui.post(new Runnable() { public void run() { loadLogin("pc", null); } }); }
        @JavascriptInterface public String mode() { return prefs.getString("mode", prefs.getString("pin", null) != null ? "pc" : ""); }
        @JavascriptInterface public String loginInfo() {
            JSONObject o = new JSONObject();
            try {
                o.put("hosts", new org.json.JSONArray(java.util.Arrays.asList(hosts())));
                o.put("hasPin", prefs.getString("pin", null) != null && prefs.getString("key", null) != null);
                o.put("mode", mode());
            } catch (Exception e) { }
            return o.toString();
        }
        @JavascriptInterface public void solo() {
            prefs.edit().putString("mode", "solo").apply();
            ui.post(new Runnable() { public void run() { loadSolo(); } });
        }
        @JavascriptInterface public void pair(final String home, final String ts, final String code) {
            ui.post(new Runnable() { public void run() {
                java.util.List<String> hs = new java.util.ArrayList<>();
                for (String h : new String[]{clean(home), clean(ts)}) if (!h.isEmpty()) hs.add(h);
                MainActivity.this.pair(hs, code);
            } });
        }
        @JavascriptInterface public void scan() { ui.post(new Runnable() { public void run() { MainActivity.this.scan(); } }); }
        @JavascriptInterface public void retry() { ui.post(new Runnable() { public void run() { offline = false; attempt = 0; connect(false); } }); }
        @JavascriptInterface public void openSaved() { ui.post(new Runnable() { public void run() { MainActivity.this.openSaved(); } }); }
        @JavascriptInterface public String waitState() {
            JSONObject o = new JSONObject();
            try { o.put("fail", waitMsg == null ? "" : waitMsg); o.put("hosts", new org.json.JSONArray(java.util.Arrays.asList(hosts()))); } catch (Exception e) { }
            return o.toString();
        }
        @JavascriptInterface public void notifPrefs(final boolean pinned, final boolean notif) {
            prefs.edit().putBoolean("pinned", pinned).putBoolean("notif", notif).putBoolean("asked", true).apply();
            setFlag("asked", true);
        }
        @JavascriptInterface public void timer(final String json) {
            ui.post(new Runnable() { public void run() {
                if (Build.VERSION.SDK_INT >= 33 && json.length() > 2 && !prefs.getBoolean("tperm", false)
                        && checkSelfPermission("android.permission.POST_NOTIFICATIONS") != 0) {
                    prefs.edit().putBoolean("tperm", true).apply();
                    requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"}, 1);
                }
                Notifier.timer(MainActivity.this, json);
            } });
        }
        /** Lets the person pick where to save a file (backup, Wrapped picture). */
        @JavascriptInterface public void saveFile(final String name, final String mime, final String b64) {
            final byte[] b;
            try { b = Base64.decode(b64, Base64.DEFAULT); } catch (Exception e) { return; }
            if (b.length > 40 * 1024 * 1024) return;
            ui.post(new Runnable() { public void run() {
                saveBytes = b;
                Intent i = new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType(mime).putExtra(Intent.EXTRA_TITLE, name);
                try { startActivityForResult(i, SAVE); } catch (Exception e) { saveBytes = null; Toast.makeText(MainActivity.this, "No app can save files here.", Toast.LENGTH_LONG).show(); }
            } });
        }
        @JavascriptInterface public void checkUpdate() { ui.post(new Runnable() { public void run() { Updater.check(MainActivity.this, true); } }); }
        @JavascriptInterface public void drawn() { ui.post(new Runnable() { public void run() { try { reportFullyDrawn(); } catch (Exception e) { } } }); }
        @JavascriptInterface public void logout() { ui.post(new Runnable() { public void run() { MainActivity.this.logout("You're logged out of WaveFlow on this phone."); } }); }
        @JavascriptInterface public void kicked() { ui.post(new Runnable() { public void run() { MainActivity.this.logout("Your PC logged this phone out."); } }); }
    }

    /** Forgets the PC, its key and everything saved from it, then asks to connect again. */
    private void logout(String why) {
        for (String h : hosts()) if (!h.isEmpty()) WebStorage.getInstance().deleteOrigin(Net.base(h));
        prefs.edit().remove("pin").remove("key").remove("hosts").remove("lastHost").remove("status").remove("mode")
                .putBoolean("notif", false).putBoolean("pinned", false).apply();
        Notifier.schedule(this);
        getSystemService(NotificationManager.class).cancelAll();
        CookieManager.getInstance().removeAllCookies(null);
        CookieManager.getInstance().flush();
        web.clearCache(true);
        web.clearHistory();
        host = null;
        offline = false;
        loadedOnce = false;
        loadLogin("pc", why + " Scan the QR code on your PC to connect again.");
    }

    private void setFlag(String k, boolean on) {
        prefs.edit().putBoolean(k, on).apply();
        ui.post(new Runnable() {
            public void run() {
                if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission("android.permission.POST_NOTIFICATIONS") != 0)
                    requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"}, 1);
                Notifier.schedule(MainActivity.this);
                Notifier.check(MainActivity.this);
            }
        });
    }

    @Override
    public void onRequestPermissionsResult(int req, String[] p, int[] r) {
        if (req == 3) {
            if (micReq != null) {
                if (r.length > 0 && r[0] == 0) micReq.grant(new String[]{PermissionRequest.RESOURCE_AUDIO_CAPTURE});
                else micReq.deny();
                micReq = null;
            }
            return;
        }
        if (req == 2) {
            if (r.length > 0 && r[0] == 0) scan();
            else askSetup("The camera is needed to scan the code. You can also type the address and pairing code.");
            return;
        }
        Notifier.check(this);
    }

    @Override
    protected void onActivityResult(int req, int res, Intent data) {
        if (req == SCAN) {
            if (res == RESULT_OK && data != null && data.getStringExtra("link") != null) handleLink(data);
            else if (data != null && data.getStringExtra("error") != null) askSetup("Couldn't open the camera. Type the address and pairing code instead.");
            else if (web.getUrl() == null) askSetup(null);
            return;
        }
        if (req == SAVE) {
            Uri u = (res == RESULT_OK && data != null) ? data.getData() : null;
            if (u != null && saveBytes != null) {
                try (OutputStream o = getContentResolver().openOutputStream(u)) { o.write(saveBytes); Toast.makeText(this, "Saved.", Toast.LENGTH_SHORT).show(); }
                catch (Exception e) { Toast.makeText(this, "Couldn't save the file.", Toast.LENGTH_LONG).show(); }
            }
            saveBytes = null;
            return;
        }
        if (req == PICK && fileCb != null) {
            Uri u = (res == RESULT_OK && data != null) ? data.getData() : null;
            fileCb.onReceiveValue(u != null ? new Uri[]{u} : null);
            fileCb = null;
            return;
        }
        super.onActivityResult(req, res, data);
    }

    @Override
    public void onBackPressed() {
        web.evaluateJavascript("(function(){if(document.querySelector('.intro,#modals .modal,.drawer')){document.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape'}));return 1}return 0})()",
                new ValueCallback<String>() {
                    public void onReceiveValue(String r) { if (!"1".equals(r)) MainActivity.super.onBackPressed(); }
                });
    }

    @Override
    protected void onPause() { resumed = false; ui.removeCallbacks(autoRetry); super.onPause(); }

    @Override
    protected void onResume() {
        super.onResume();
        // Coming back to the app: switch between home Wi-Fi and Tailscale if needed, and pull the latest.
        resumed = true;
        try { Notifier.pinned(this); } catch (Exception e) { }
        Updater.check(this, false);
        if (loadedOnce && host != null && prefs.getString("pin", null) != null) connect(true);
        else if (host == null && onWaitPage()) { ui.removeCallbacks(autoRetry); connect(false); }
    }
}
