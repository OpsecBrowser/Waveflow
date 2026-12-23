package app.uploadplanner;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import org.json.JSONObject;

/** Wakes up every ~15 minutes (and after a restart), refreshes progress from the PC if it can, and notifies. */
public class Alarm extends BroadcastReceiver {
    @Override
    public void onReceive(final Context ctx, Intent intent) {
        final Context c = ctx.getApplicationContext();
        String act = intent.getAction() == null ? "" : intent.getAction();
        if (!act.endsWith("TICK") && !act.endsWith("REPIN")) Notifier.log(c, "Woke up: " + act.replace("app.uploadplanner.", "").replace("android.intent.action.", ""));
        if ("app.uploadplanner.REPIN".equals(intent.getAction())) {
            // Swiped away: put it straight back (a short wait so Android has finished removing the old one).
            final PendingResult pr = goAsync();
            new android.os.Handler(android.os.Looper.getMainLooper()).postDelayed(new Runnable() {
                public void run() { try { Notifier.pinned(c); } finally { pr.finish(); } }
            }, 700);
            return;
        }
        if ("app.uploadplanner.SNOOZE".equals(intent.getAction())) {
            Notifier.snooze(c, 30);
            return;
        }
        final boolean nudge = "app.uploadplanner.NUDGE".equals(intent.getAction()), rem = "app.uploadplanner.REM".equals(intent.getAction());
        if ("app.uploadplanner.PCH".equals(intent.getAction())) {
            Notifier.shiftChannel(c, intent.getIntExtra("d", 1));
            return;
        }
        if ("app.uploadplanner.POST".equals(intent.getAction())) {
            Notifier.channels(c);
            Notifier.alert(c, intent.getIntExtra("id", 5000), intent.getStringExtra("t"), intent.getStringExtra("l"));
            return;
        }
        if (Intent.ACTION_BOOT_COMPLETED.equals(intent.getAction()) || "android.intent.action.MY_PACKAGE_REPLACED".equals(intent.getAction())) {
            Notifier.channels(c);
            Notifier.schedule(c);
        }
        final PendingResult done = goAsync();
        new Thread(new Runnable() {
            public void run() {
                try {
                    refresh(c);
                    Notifier.channels(c);
                    Notifier.check(c, nudge);
                    if (rem) Notifier.scheduleNext(c);
                } finally {
                    done.finish();
                }
            }
        }).start();
    }

    static void refresh(Context c) {
        SharedPreferences p = Notifier.prefs(c);
        String pin = p.getString("pin", null), key = p.getString("key", null);
        if (pin == null || key == null) return;
        boolean any = false;
        for (String h : p.getString("hosts", "").split(",")) {
            if (h.trim().isEmpty()) continue;
            try {
                JSONObject o = new JSONObject(Net.get(h, "/api/status", pin, key, 3000));
                JSONObject st = o.optJSONObject("status");
                if (st == null) return;
                if (o.optJSONObject("rem") != null) st.put("rem", o.getJSONObject("rem"));
                p.edit().putString("status", st.toString()).putLong("lastPull", System.currentTimeMillis()).apply();
                return;
            } catch (Exception e) { /* try the next address */ }
        }
    }
}
