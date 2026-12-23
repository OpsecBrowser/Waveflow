package app.uploadplanner;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.PendingIntent;
import android.app.ProgressDialog;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.DialogInterface;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.content.pm.PackageInstaller;
import android.net.Uri;
import android.os.Build;
import android.widget.Toast;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.URL;
import java.security.MessageDigest;
import javax.net.ssl.HttpsURLConnection;
import org.json.JSONObject;

/** Checks GitHub Releases for a newer WaveFlow and installs it. Android itself refuses an APK signed with another key. */
public final class Updater extends BroadcastReceiver {
    static final String BASE = "https://github.com/OpsecBrowser/waveflow/releases/latest/download/";
    static volatile boolean busy;

    static HttpsURLConnection open(String u) throws Exception {
        HttpsURLConnection c = (HttpsURLConnection) new URL(u).openConnection();
        c.setConnectTimeout(8000);
        c.setReadTimeout(20000);
        if (c.getResponseCode() != 200) throw new Exception("HTTP " + c.getResponseCode());
        return c;
    }

    static long mine(Context c) throws Exception {
        PackageInfo p = c.getPackageManager().getPackageInfo(c.getPackageName(), 0);
        return Build.VERSION.SDK_INT >= 28 ? p.getLongVersionCode() : p.versionCode;
    }

    /** ask = the person pressed "Check for updates", so also say when there is nothing new. */
    static void check(final Activity a, final boolean ask) {
        final long last = Notifier.prefs(a).getLong("lastUpd", 0);
        if (busy || (!ask && System.currentTimeMillis() - last < 6 * 3600000L)) return;
        busy = true;
        new Thread(new Runnable() { public void run() {
            JSONObject v = null; boolean newer = false; String err = null;
            try {
                HttpsURLConnection c = open(BASE + "version.json");
                InputStream in = c.getInputStream();
                ByteArrayOutputStream o = new ByteArrayOutputStream();
                byte[] b = new byte[4096]; int n;
                while ((n = in.read(b)) > 0 && o.size() < 65536) o.write(b, 0, n);
                in.close();
                v = new JSONObject(o.toString("UTF-8"));
                newer = v.optLong("code") > mine(a);
                Notifier.prefs(a).edit().putLong("lastUpd", System.currentTimeMillis()).apply();
            } catch (Exception e) { err = String.valueOf(e.getMessage()); }
            busy = false;
            final JSONObject f = v; final boolean nw = newer; final String er = err;
            a.runOnUiThread(new Runnable() { public void run() {
                if (a.isFinishing()) return;
                if (nw) offer(a, f);
                else if (ask) Toast.makeText(a, er == null ? "You have the newest WaveFlow." : "Couldn't check for updates. Are you online?", Toast.LENGTH_LONG).show();
            } });
        } }).start();
    }

    private static void offer(final Activity a, final JSONObject v) {
        new AlertDialog.Builder(a).setTitle("WaveFlow " + v.optString("name") + " is out")
                .setMessage(v.optString("notes", "Your data stays as it is."))
                .setNegativeButton("Later", null)
                .setPositiveButton("Update", new DialogInterface.OnClickListener() {
                    public void onClick(DialogInterface d, int w) { start(a, v); }
                }).show();
    }

    private static void start(final Activity a, final JSONObject v) {
        if (!a.getPackageManager().canRequestPackageInstalls()) {
            Toast.makeText(a, "Allow WaveFlow to install updates, then come back and tap Update again.", Toast.LENGTH_LONG).show();
            Notifier.prefs(a).edit().remove("lastUpd").apply();
            try { a.startActivity(new Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + a.getPackageName()))); } catch (Exception e) { }
            return;
        }
        final ProgressDialog pd = new ProgressDialog(a);
        pd.setMessage("Downloading WaveFlow " + v.optString("name"));
        pd.setProgressStyle(ProgressDialog.STYLE_HORIZONTAL);
        pd.setCancelable(false);
        pd.show();
        new Thread(new Runnable() { public void run() {
            String err = null;
            try { download(a, v.optString("sha256"), pd); } catch (Exception e) { err = String.valueOf(e.getMessage()); }
            final String er = err;
            a.runOnUiThread(new Runnable() { public void run() {
                try { pd.dismiss(); } catch (Exception e) { }
                if (er != null) Toast.makeText(a, "The update didn't download: " + er, Toast.LENGTH_LONG).show();
            } });
        } }).start();
    }

    private static void download(Context c, String sha, ProgressDialog pd) throws Exception {
        PackageInstaller pi = c.getPackageManager().getPackageInstaller();
        PackageInstaller.SessionParams sp = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        sp.setAppPackageName(c.getPackageName());
        int id = pi.createSession(sp);
        PackageInstaller.Session s = pi.openSession(id);
        try {
            HttpsURLConnection h = open(BASE + "WaveFlow.apk");
            int len = h.getContentLength(); long got = 0;
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            InputStream in = h.getInputStream();
            OutputStream out = s.openWrite("waveflow.apk", 0, -1);
            byte[] b = new byte[32768]; int n;
            while ((n = in.read(b)) > 0) {
                out.write(b, 0, n); md.update(b, 0, n); got += n;
                if (len > 0) pd.setProgress((int) (got * 100 / len));
            }
            s.fsync(out); out.close(); in.close();
            StringBuilder hex = new StringBuilder();
            for (byte x : md.digest()) hex.append(String.format("%02x", x));
            if (!hex.toString().equalsIgnoreCase(sha)) throw new Exception("the file was damaged on the way");
            // Mutable, because Android adds the install status to this intent.
            Intent i = new Intent(c, Updater.class);
            int fl = PendingIntent.FLAG_UPDATE_CURRENT | (Build.VERSION.SDK_INT >= 31 ? 0x02000000 : 0);
            s.commit(PendingIntent.getBroadcast(c, 77, i, fl).getIntentSender());
        } catch (Exception e) { s.abandon(); throw e; }
        finally { s.close(); }
    }

    /** Install status from Android. Not exported, because it opens the intent it is given. */
    @Override public void onReceive(Context c, Intent i) {
        int st = i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
        if (st == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            Intent ask = i.getParcelableExtra(Intent.EXTRA_INTENT);
            if (ask != null) try { c.startActivity(ask.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); } catch (Exception e) { Notifier.log(c, "Update prompt failed: " + e); }
        } else if (st != PackageInstaller.STATUS_SUCCESS) Notifier.log(c, "Update not installed: " + i.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE));
    }
}
