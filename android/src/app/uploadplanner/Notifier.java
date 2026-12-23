package app.uploadplanner;

import android.app.AlarmManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Build;
import android.os.SystemClock;
import java.text.SimpleDateFormat;
import java.util.ArrayList;
import java.util.Calendar;
import java.util.Date;
import java.util.List;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONObject;

/** Reminder notifications and the pinned progress notification. */
final class Notifier {
    static final String CH_REM = "reminders", CH_PIN = "progress", CH_TIMER = "stopwatch";
    static final int ID_PIN = 1, ID_REM = 2, ID_MORNING = 3, ID_TIMER = 4, ID_CI = 6;

    static SharedPreferences prefs(Context c) { return c.getSharedPreferences("planner", Context.MODE_PRIVATE); }

    static String day(Date d) { return new SimpleDateFormat("yyyy-MM-dd", Locale.US).format(d); }

    static void channels(Context c) {
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        NotificationChannel r = new NotificationChannel(CH_REM, "Reminders", NotificationManager.IMPORTANCE_HIGH);
        r.setDescription("When today's uploads aren't done yet, and the morning catch-up alert");
        nm.createNotificationChannel(r);
        NotificationChannel p = new NotificationChannel(CH_PIN, "Pinned progress", NotificationManager.IMPORTANCE_LOW);
        p.setDescription("Today's progress, always in your notifications");
        p.setShowBadge(false);
        nm.createNotificationChannel(p);
        NotificationChannel t = new NotificationChannel(CH_TIMER, "Stopwatch", NotificationManager.IMPORTANCE_LOW);
        t.setDescription("A running stopwatch or timer, ticking in your notifications");
        t.setShowBadge(false);
        nm.createNotificationChannel(t);
    }

    /** Shows running stopwatches and timers with a live clock. json: [{label, base} or {label, end}] */
    static void timer(Context c, String json) {
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        try {
            JSONArray a = new JSONArray(json);
            if (a.length() == 0) { nm.cancel(ID_TIMER); return; }
            channels(c);
            JSONObject f = a.getJSONObject(0);
            boolean cd = f.has("end");
            Notification.Builder nb = new Notification.Builder(c, CH_TIMER)
                    .setSmallIcon(R_STAT)
                    .setContentTitle(f.optString("label", "Stopwatch"))
                    .setContentText((cd ? "Timer running" : "Stopwatch running") + (a.length() > 1 ? ", " + (a.length() - 1) + " more" : ""))
                    .setUsesChronometer(true)
                    .setShowWhen(true)
                    .setWhen(cd ? f.getLong("end") : f.getLong("base"))
                    .setOngoing(true)
                    .setOnlyAlertOnce(true)
                    .setLargeIcon(largeIcon(c))
                    .setSubText(cd ? "Timer" : "Stopwatch")
                    .setColor(mix(themeAcc(prefs(c)), 0xff120d1a, 0.55f))
                    .setColorized(true)
                    .setCategory(Notification.CATEGORY_STOPWATCH)
                    .setContentIntent(openApp(c));
            if (cd && android.os.Build.VERSION.SDK_INT >= 24) nb.setChronometerCountDown(true);
            nm.notify(ID_TIMER, nb.build());
        } catch (SecurityException e) { /* notifications not allowed */ }
        catch (Exception e) { nm.cancel(ID_TIMER); }
    }

    static PendingIntent openApp(Context c) {
        Intent i = new Intent(c, MainActivity.class);
        i.setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        return PendingIntent.getActivity(c, 0, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** Sets alarms 10 minutes before and at each planned posting time. */
    static void posts(Context c, JSONArray a) {
        AlarmManager am = c.getSystemService(AlarmManager.class);
        SharedPreferences p = prefs(c);
        for (String id : p.getString("postIds", "").split(",")) {
            if (id.isEmpty()) continue;
            am.cancel(PendingIntent.getBroadcast(c, Integer.parseInt(id), new Intent(c, Alarm.class).setAction("app.uploadplanner.POST"), PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
        }
        StringBuilder ids = new StringBuilder();
        long now = System.currentTimeMillis();
        for (int i = 0; a != null && i < a.length() && i < 20; i++) {
            JSONObject o = a.optJSONObject(i);
            if (o == null) continue;
            for (int lead = 0; lead < 2; lead++) {
                long at = o.optLong("at") - lead * 600000L;
                if (at <= now) continue;
                int rc = 5000 + i * 2 + lead;
                Intent it = new Intent(c, Alarm.class).setAction("app.uploadplanner.POST").putExtra("t", lead == 1 ? "Posting in 10 minutes" : "Time to post").putExtra("l", o.optString("l")).putExtra("id", rc);
                am.setWindow(AlarmManager.RTC_WAKEUP, at, 60000, PendingIntent.getBroadcast(c, rc, it, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
                ids.append(rc).append(',');
            }
        }
        p.edit().putString("postIds", ids.toString()).apply();
    }

    static void schedule(Context c) {
        SharedPreferences p = prefs(c);
        AlarmManager am = c.getSystemService(AlarmManager.class);
        Intent i = new Intent(c, Alarm.class).setAction("app.uploadplanner.TICK");
        PendingIntent pi = PendingIntent.getBroadcast(c, 0, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        am.cancel(pi);
        if (p.getBoolean("notif", true) || p.getBoolean("pinned", false)) {
            am.setInexactRepeating(AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + 60000,
                    AlarmManager.INTERVAL_FIFTEEN_MINUTES, pi);
        }
        scheduleNext(c);
    }

    static boolean exactOk(Context c) {
        return Build.VERSION.SDK_INT < 31 || c.getSystemService(AlarmManager.class).canScheduleExactAlarms();
    }

    static void wake(Context c, PendingIntent pi, long at) {
        AlarmManager am = c.getSystemService(AlarmManager.class);
        if (exactOk(c)) am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, pi);
        else am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, pi);
    }

    static PendingIntent remIntent(Context c, String action, int code) {
        return PendingIntent.getBroadcast(c, code, new Intent(c, Alarm.class).setAction(action), PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** One alarm at the next reminder time, allowed to fire in Doze, so reminders land on time instead of hours late. */
    static void scheduleNext(Context c) {
        SharedPreferences p = prefs(c);
        PendingIntent pi = remIntent(c, "app.uploadplanner.REM", 7);
        AlarmManager am = c.getSystemService(AlarmManager.class);
        am.cancel(pi);
        if (!p.getBoolean("notif", true)) { log(c, "Reminders are off in WaveFlow"); return; }
        JSONObject rem;
        try {
            rem = new JSONObject(p.getString("status", "{}")).optJSONObject("rem");
            if (rem == null) rem = new JSONObject(p.getString("rem", "{}"));
        } catch (Exception e) { rem = new JSONObject(); }
        if (!rem.has("every") && !rem.has("count")) { try { rem.put("every", 120).put("allday", false).put("from", "09:00").put("to", "23:00"); } catch (Exception e) { } }
        Calendar now = Calendar.getInstance();
        int mins = now.get(Calendar.HOUR_OF_DAY) * 60 + now.get(Calendar.MINUTE);
        List<Integer> all = new ArrayList<>();
        for (int t : times(rem)) all.add(t);
        all.add(hm(rem.optString("morning", "09:00"), 540));
        try {
            JSONArray ci = new JSONObject(p.getString("status", "{}")).optJSONArray("ci");
            for (int i = 0; ci != null && i < ci.length(); i++) { int t = hm(ci.optString(i), -1); if (t >= 0) all.add(t); }
        } catch (Exception e) { }
        int best = -1;
        for (int t : all) if (t > mins && (best < 0 || t < best)) best = t;
        Calendar at = (Calendar) now.clone();
        at.set(Calendar.SECOND, 5); at.set(Calendar.MILLISECOND, 0);
        if (best < 0) {
            best = 1440;
            for (int t : all) best = Math.min(best, t);
            at.add(Calendar.DAY_OF_MONTH, 1);
        }
        at.set(Calendar.HOUR_OF_DAY, best / 60); at.set(Calendar.MINUTE, best % 60);
        wake(c, pi, at.getTimeInMillis());
        boolean same = p.getLong("nextRem", 0) == at.getTimeInMillis();
        p.edit().putLong("nextRem", at.getTimeInMillis()).apply();
        if (!same) log(c, "Next reminder check set for " + new SimpleDateFormat("EEE HH:mm", Locale.US).format(at.getTime()) + (exactOk(c) ? " (on time)" : " (Android may delay it)"));
    }

    static void snooze(Context c, int minutes) {
        c.getSystemService(NotificationManager.class).cancel(ID_REM);
        wake(c, remIntent(c, "app.uploadplanner.NUDGE", 8), System.currentTimeMillis() + minutes * 60000L);
    }

    static void log(Context c, String m) {
        SharedPreferences p = prefs(c);
        String l = new SimpleDateFormat("d MMM HH:mm", Locale.US).format(new Date()) + "  " + m + "\n" + p.getString("dlog", "");
        if (l.length() > 4000) l = l.substring(0, 4000);
        p.edit().putString("dlog", l).apply();
    }

    static String plural(int n, String one, String many) { return n + " " + (n == 1 ? one : many); }

    static String typeName(String t, int n) { return t.equals("shorts") ? (n == 1 ? "Short" : "Shorts") : (n == 1 ? "video" : "videos"); }

    static String tname(JSONObject types, String t, int n) {
        JSONObject x = types == null ? null : types.optJSONObject(t);
        if (x != null) return n == 1 ? x.optString("one", t) : x.optString("many", t);
        return t.equals("shorts") ? (n == 1 ? "Short" : "Shorts") : t.equals("videos") ? (n == 1 ? "Video" : "Videos") : t;
    }

    /** shorts, videos, then the person's own types in the order they appear. */
    static List<String> keys(JSONObject prog, JSONObject types) {
        List<String> out = new ArrayList<>();
        out.add("shorts"); out.add("videos");
        for (JSONObject o : new JSONObject[]{types, prog}) {
            if (o == null) continue;
            java.util.Iterator<String> it = o.keys();
            while (it.hasNext()) { String k = it.next(); if (!out.contains(k)) out.add(k); }
        }
        return out;
    }

    static String bar(int u, int g) {
        int n = 10, f = g <= 0 ? 0 : Math.round(n * Math.min(u, g) / (float) g);
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < n; i++) b.append(i < f ? '▰' : '▱');
        return b.toString();
    }

    static android.graphics.Bitmap largeIcon(Context c) {
        try { return android.graphics.BitmapFactory.decodeResource(c.getResources(), 0x7f010000); } catch (Exception e) { return null; }
    }

    static PendingIntent repin(Context c) {
        Intent i = new Intent(c, Alarm.class).setAction("app.uploadplanner.REPIN");
        return PendingIntent.getBroadcast(c, 1, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** One channel's row on the pinned card. */
    static final class Row { String name; List<String> labels = new ArrayList<>(); List<int[]> nums = new ArrayList<>(); int behind; }

    static int mix(int a, int b, float t) {
        int r = (int) (((a >> 16) & 255) * (1 - t) + ((b >> 16) & 255) * t), g = (int) (((a >> 8) & 255) * (1 - t) + ((b >> 8) & 255) * t), bl = (int) ((a & 255) * (1 - t) + (b & 255) * t);
        return 0xff000000 | (r << 16) | (g << 8) | bl;
    }

    static int themeAcc(SharedPreferences p) {
        try { return 0xff000000 | Integer.parseInt(new JSONObject(p.getString("status", "{}")).optString("acc", "#5ab4ea").replace("#", ""), 16); }
        catch (Exception e) { return 0xff5ab4ea; }
    }

    /** Draws the expanded card: today's ring, then a progress bar per channel and type, in the app's theme colours. */
    static android.graphics.Bitmap card(Context c, String title, int u, int g, List<Row> rows, int acc) {
        int W = 1040, rowH = 0;
        for (Row r : rows) rowH += 58 + 46 * r.labels.size();
        int H = Math.max(300, 200 + rowH);
        android.graphics.Bitmap bm = android.graphics.Bitmap.createBitmap(W, H, android.graphics.Bitmap.Config.ARGB_8888);
        android.graphics.Canvas cv = new android.graphics.Canvas(bm);
        android.graphics.Paint pt = new android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG);
        int bg = mix(acc, 0xff120d1a, 0.86f), bg2 = mix(acc, 0xff120d1a, 0.62f);
        pt.setShader(new android.graphics.LinearGradient(0, 0, W, H, bg, bg2, android.graphics.Shader.TileMode.CLAMP));
        cv.drawRoundRect(new android.graphics.RectF(0, 0, W, H), 48, 48, pt);
        pt.setShader(null);
        pt.setColor(acc); cv.drawRect(0, 0, W, 10, pt);
        // ring
        float cx = W - 140, cy = 120, rr = 78;
        pt.setStyle(android.graphics.Paint.Style.STROKE); pt.setStrokeWidth(22); pt.setStrokeCap(android.graphics.Paint.Cap.ROUND);
        pt.setColor(0x33ffffff); cv.drawCircle(cx, cy, rr, pt);
        pt.setColor(acc); if (g > 0) cv.drawArc(new android.graphics.RectF(cx - rr, cy - rr, cx + rr, cy + rr), -90, 360f * Math.min(u, g) / g, false, pt);
        pt.setStyle(android.graphics.Paint.Style.FILL);
        android.graphics.Typeface bold = android.graphics.Typeface.create("sans-serif-black", android.graphics.Typeface.NORMAL), med = android.graphics.Typeface.create("sans-serif-medium", android.graphics.Typeface.NORMAL);
        pt.setTypeface(bold); pt.setTextAlign(android.graphics.Paint.Align.CENTER); pt.setColor(0xffffffff); pt.setTextSize(52);
        cv.drawText(g > 0 ? Math.round(100f * Math.min(u, g) / g) + "%" : "–", cx, cy + 18, pt);
        pt.setTextAlign(android.graphics.Paint.Align.LEFT);
        pt.setTextSize(30); pt.setTypeface(med); pt.setColor(acc);
        cv.drawText(new java.text.SimpleDateFormat("EEEE, d MMMM", java.util.Locale.getDefault()).format(new Date()), 56, 78, pt);
        pt.setTextSize(58); pt.setTypeface(bold); pt.setColor(0xffffffff);
        String t = title; while (pt.measureText(t) > W - 340 && t.length() > 4) t = t.substring(0, t.length() - 2);
        cv.drawText(t.equals(title) ? t : t + "…", 56, 150, pt);
        float y = 214;
        for (Row r : rows) {
            pt.setTypeface(bold); pt.setTextSize(34); pt.setColor(0xffffffff);
            cv.drawText(r.name, 56, y + 8, pt);
            if (r.behind > 0) {
                pt.setTypeface(med); pt.setTextSize(26); pt.setColor(0xffffb4c4); pt.setTextAlign(android.graphics.Paint.Align.RIGHT);
                cv.drawText(r.behind + " behind", W - 56, y + 8, pt); pt.setTextAlign(android.graphics.Paint.Align.LEFT);
            }
            y += 30;
            for (int k = 0; k < r.labels.size(); k++) {
                int[] n = r.nums.get(k);
                float x0 = 300, x1 = W - 150;
                pt.setTypeface(med); pt.setTextSize(28); pt.setColor(0xccffffff);
                cv.drawText(r.labels.get(k), 56, y + 30, pt);
                int segs = Math.min(n[1], 12);
                float gap = 8, sw = ((x1 - x0) - gap * (segs - 1)) / segs, filled = segs * Math.min(n[0], n[1]) / (float) n[1];
                for (int q = 0; q < segs; q++) {
                    float a0 = x0 + q * (sw + gap);
                    pt.setColor(q < filled ? (n[0] >= n[1] ? 0xff6ee7a8 : mix(acc, 0xffffffff, 0.25f * q / segs)) : 0x26ffffff);
                    cv.drawRoundRect(new android.graphics.RectF(a0, y + 10, a0 + sw, y + 34), 12, 12, pt);
                }
                pt.setTypeface(bold); pt.setColor(0xffffffff); pt.setTextAlign(android.graphics.Paint.Align.RIGHT);
                cv.drawText(n[0] >= n[1] ? "✓ " + n[1] : n[0] + "/" + n[1], W - 56, y + 32, pt);
                pt.setTextAlign(android.graphics.Paint.Align.LEFT);
                y += 46;
            }
            y += 28;
        }
        if (rows.isEmpty()) { pt.setTypeface(med); pt.setTextSize(32); pt.setColor(0xccffffff); cv.drawText("Open WaveFlow to load today's goals.", 56, 230, pt); }
        return bm;
    }

    /** The pinned progress notification: a themed card with a ring and bars per channel. */
    static Notification buildPinned(Context c) {
        SharedPreferences p = prefs(c);
        String title = "Open WaveFlow to load today";
        List<String> lines = new ArrayList<>();
        List<Row> rows = new ArrayList<>();
        int u = 0, g = 0, behindAll = 0;
        try {
            JSONObject st = new JSONObject(p.getString("status", "{}"));
            JSONObject types = st.optJSONObject("types");
            boolean fresh = day(new Date()).equals(st.optString("date"));
            JSONArray chans = st.optJSONArray("chans");
            for (int i = 0; chans != null && i < chans.length(); i++) {
                JSONObject ch = chans.getJSONObject(i);
                JSONObject prog = ch.optJSONObject("prog"), behind = ch.optJSONObject("behind");
                List<String> bits = new ArrayList<>();
                Row row = new Row(); row.name = ch.optString("name");
                for (String t : keys(prog, types)) {
                    JSONObject x = prog == null ? null : prog.optJSONObject(t);
                    if (x == null || x.optInt("g") == 0) continue;
                    String per = x.optString("per", "day");
                    int xg = x.optInt("g"), xu = fresh || !per.equals("day") ? Math.min(x.optInt("u"), xg) : 0;
                    String perTxt = per.equals("week") ? " this week" : per.equals("month") ? " this month" : "";
                    bits.add((xu >= xg ? "✓ " : "") + tname(types, t, 2) + " " + xu + "/" + xg + (per.equals("week") ? " wk" : per.equals("month") ? " mo" : ""));
                    row.labels.add(tname(types, t, 2) + perTxt); row.nums.add(new int[]{xu, xg});
                    if (per.equals("day")) { u += xu; g += xg; }
                }
                int b = 0;
                if (behind != null) { java.util.Iterator<String> it = behind.keys(); while (it.hasNext()) b += behind.optInt(it.next()); }
                behindAll += b; row.behind = b;
                if (bits.isEmpty()) continue;
                rows.add(row);
                lines.add(ch.optString("name") + ": " + android.text.TextUtils.join(", ", bits) + (b > 0 ? ", " + b + " behind" : ""));
            }
            if (g > 0) title = u >= g ? "All done today, great work" : g - u == 1 ? "One upload left today" : (g - u) + " uploads left today";
            else if (!lines.isEmpty()) title = "Your upload progress";
        } catch (Exception e) { /* keep the default text */ }
        int acc = themeAcc(p);
        if (p.getBoolean("player", false)) return buildPlayer(c, p, rows, u, g, behindAll, acc);
        Notification.Builder nb = new Notification.Builder(c, CH_PIN)
                .setSmallIcon(R_STAT)
                .setLargeIcon(largeIcon(c))
                .setContentTitle(title)
                .setContentText(lines.isEmpty() ? "Tap to open WaveFlow" : g > 0 ? bar(u, g) + "  " + u + " of " + g + " uploaded" : lines.get(0))
                .setSubText(behindAll > 0 ? behindAll + " behind" : "Today")
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setShowWhen(false)
                .setProgress(Math.max(g, 1), Math.min(u, g), false)
                .setColor(mix(acc, 0xff120d1a, 0.8f))
                .setColorized(true)
                .setCategory(Notification.CATEGORY_PROGRESS)
                .setContentIntent(openApp(c))
                .setDeleteIntent(repin(c))
                .addAction(new Notification.Action.Builder(null, "Open WaveFlow", openApp(c)).build());
        try {
            Notification.BigPictureStyle bs = new Notification.BigPictureStyle().bigPicture(card(c, title, u, g, rows, acc)).setSummaryText(lines.isEmpty() ? "Tap to open" : behindAll > 0 ? behindAll + " in your backlog" : g > 0 && u >= g ? "Nice work today" : "Keep going");
            bs.bigLargeIcon((android.graphics.Bitmap) null);
            nb.setStyle(bs);
        } catch (Throwable e) {
            Notification.InboxStyle style = new Notification.InboxStyle().setBigContentTitle(title);
            for (String l : lines) style.addLine(l);
            nb.setStyle(style);
        }
        if (Build.VERSION.SDK_INT >= 31) nb.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        Notification n = nb.build();
        n.flags |= Notification.FLAG_NO_CLEAR | Notification.FLAG_ONGOING_EVENT;
        return n;
    }

    static android.media.session.MediaSession session;

    static PendingIntent pch(Context c, int d) {
        Intent i = new Intent(c, Alarm.class).setAction("app.uploadplanner.PCH").putExtra("d", d);
        return PendingIntent.getBroadcast(c, 10 + d, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    static void shiftChannel(Context c, int d) {
        SharedPreferences p = prefs(c);
        p.edit().putInt("pch", p.getInt("pch", -1) + d).apply();
        pinned(c);
    }

    /** Small white glyph for the player buttons: 0 back, 1 play, 2 forward. */
    static android.graphics.drawable.Icon glyph(int k) {
        android.graphics.Bitmap b = android.graphics.Bitmap.createBitmap(96, 96, android.graphics.Bitmap.Config.ARGB_8888);
        android.graphics.Canvas cv = new android.graphics.Canvas(b);
        android.graphics.Paint pt = new android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG);
        pt.setColor(0xffffffff);
        android.graphics.Path pa = new android.graphics.Path();
        if (k == 1) { pa.moveTo(30, 18); pa.lineTo(80, 48); pa.lineTo(30, 78); pa.close(); }
        else {
            boolean f = k == 2;
            float x0 = f ? 18 : 78, x1 = f ? 64 : 32;
            pa.moveTo(x0, 22); pa.lineTo(x1, 48); pa.lineTo(x0, 74); pa.close();
            cv.drawRect(f ? 66 : 18, 22, f ? 78 : 30, 74, pt);
        }
        cv.drawPath(pa, pt);
        return android.graphics.drawable.Icon.createWithBitmap(b);
    }

    /** Square "album art": the number left, big, over the theme colour, with a ring. */
    static android.graphics.Bitmap cover(String big, String small, String sub, int u, int g, int acc) {
        int W = 720;
        android.graphics.Bitmap bm = android.graphics.Bitmap.createBitmap(W, W, android.graphics.Bitmap.Config.ARGB_8888);
        android.graphics.Canvas cv = new android.graphics.Canvas(bm);
        android.graphics.Paint pt = new android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG);
        pt.setShader(new android.graphics.LinearGradient(0, 0, W, W, mix(acc, 0xff120d1a, 0.35f), mix(acc, 0xff120d1a, 0.85f), android.graphics.Shader.TileMode.CLAMP));
        cv.drawRect(0, 0, W, W, pt);
        pt.setShader(null);
        pt.setColor(0x14ffffff);
        for (int y = 0; y < W; y += 6) cv.drawRect(0, y, W, y + 2, pt);
        float cx = W / 2f, cy = W / 2f - 20, r = 250;
        pt.setStyle(android.graphics.Paint.Style.STROKE); pt.setStrokeWidth(34); pt.setStrokeCap(android.graphics.Paint.Cap.ROUND);
        pt.setColor(0x33ffffff); cv.drawCircle(cx, cy, r, pt);
        pt.setColor(0xffffffff); if (g > 0 && u > 0) cv.drawArc(new android.graphics.RectF(cx - r, cy - r, cx + r, cy + r), -90, 360f * Math.min(u, g) / g, false, pt);
        pt.setStyle(android.graphics.Paint.Style.FILL);
        pt.setTextAlign(android.graphics.Paint.Align.CENTER); pt.setColor(0xffffffff);
        pt.setTypeface(android.graphics.Typeface.create("sans-serif-black", android.graphics.Typeface.NORMAL));
        pt.setTextSize(big.length() > 2 ? 190 : 260); cv.drawText(big, cx, cy + 80, pt);
        pt.setTypeface(android.graphics.Typeface.create("sans-serif-medium", android.graphics.Typeface.NORMAL));
        pt.setTextSize(52); cv.drawText(small, cx, cy + 150, pt);
        pt.setTextSize(40); pt.setColor(0xccffffff); cv.drawText(sub, cx, W - 46, pt);
        return bm;
    }

    /** "Now playing" style card: track = videos left, artist = channel, seek bar = progress. Back and forward flip channels. */
    static Notification buildPlayer(Context c, SharedPreferences p, List<Row> rows, int u, int g, int behind, int acc) {
        int n = rows.size(), pi = p.getInt("pch", -1);
        if (n == 0 || pi < -1 || pi >= n) { pi = -1; p.edit().putInt("pch", -1).apply(); }
        String artist; int cu = u, cg = g;
        if (pi >= 0) {
            Row r = rows.get(pi); cu = 0; cg = 0;
            for (int[] x : r.nums) { cu += x[0]; cg += x[1]; }
            artist = r.name + (r.behind > 0 ? ", " + r.behind + " behind" : "");
        } else artist = n > 1 ? "All channels" + (behind > 0 ? ", " + behind + " behind" : "") : n == 1 ? rows.get(0).name : "WaveFlow";
        int left = Math.max(0, cg - cu);
        String title = cg == 0 ? "Nothing planned today" : left == 0 ? "All done, great work" : left == 1 ? "1 video left" : left + " videos left";
        String album = cg > 0 ? cu + " of " + cg + " uploaded" : "Today";
        android.graphics.Bitmap art = cover(cg > 0 ? String.valueOf(left) : "–", left == 1 ? "video left" : "videos left", new SimpleDateFormat("EEE d MMM", Locale.getDefault()).format(new Date()), cu, cg, acc);
        if (session == null) {
            session = new android.media.session.MediaSession(c.getApplicationContext(), "WaveFlow");
            final Context app = c.getApplicationContext();
            session.setCallback(new android.media.session.MediaSession.Callback() {
                @Override public void onSkipToNext() { shiftChannel(app, 1); }
                @Override public void onSkipToPrevious() { shiftChannel(app, -1); }
                @Override public void onPlay() { open(app); }
                @Override public void onPause() { open(app); }
            }, new android.os.Handler(android.os.Looper.getMainLooper()));
            session.setSessionActivity(openApp(c));
        }
        long dur = Math.max(cg, 1) * 1000L;
        session.setMetadata(new android.media.MediaMetadata.Builder()
                .putString(android.media.MediaMetadata.METADATA_KEY_TITLE, title)
                .putString(android.media.MediaMetadata.METADATA_KEY_ARTIST, artist)
                .putString(android.media.MediaMetadata.METADATA_KEY_ALBUM, album)
                .putLong(android.media.MediaMetadata.METADATA_KEY_DURATION, dur)
                .putBitmap(android.media.MediaMetadata.METADATA_KEY_ALBUM_ART, art)
                .build());
        session.setPlaybackState(new android.media.session.PlaybackState.Builder()
                .setState(android.media.session.PlaybackState.STATE_PAUSED, Math.min(cu, Math.max(cg, 1)) * 1000L, 0f)
                .setActions(android.media.session.PlaybackState.ACTION_PLAY | android.media.session.PlaybackState.ACTION_PLAY_PAUSE
                        | (n > 1 ? android.media.session.PlaybackState.ACTION_SKIP_TO_NEXT | android.media.session.PlaybackState.ACTION_SKIP_TO_PREVIOUS : 0))
                .build());
        session.setActive(true);
        Notification.Builder nb = new Notification.Builder(c, CH_PIN)
                .setSmallIcon(R_STAT)
                .setLargeIcon(art)
                .setContentTitle(title)
                .setContentText(artist)
                .setSubText(album)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setShowWhen(false)
                .setColor(mix(acc, 0xff120d1a, 0.5f))
                .setColorized(true)
                .setVisibility(Notification.VISIBILITY_PUBLIC)
                .setContentIntent(openApp(c))
                .setDeleteIntent(repin(c));
        if (n > 1) nb.addAction(new Notification.Action.Builder(glyph(0), "Previous channel", pch(c, -1)).build());
        nb.addAction(new Notification.Action.Builder(glyph(1), "Open WaveFlow", openApp(c)).build());
        if (n > 1) nb.addAction(new Notification.Action.Builder(glyph(2), "Next channel", pch(c, 1)).build());
        Notification.MediaStyle ms = new Notification.MediaStyle().setMediaSession(session.getSessionToken());
        ms.setShowActionsInCompactView(n > 1 ? new int[]{0, 1, 2} : new int[]{0});
        nb.setStyle(ms);
        if (Build.VERSION.SDK_INT >= 31) nb.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        Notification nt = nb.build();
        nt.flags |= Notification.FLAG_NO_CLEAR | Notification.FLAG_ONGOING_EVENT;
        return nt;
    }

    static void open(Context c) {
        try { openApp(c).send(); } catch (Exception e) { }
    }

    static void post(Context c, int id, Notification n) {
        try { c.getSystemService(NotificationManager.class).notify(id, n); } catch (SecurityException e) { /* notifications not allowed */ }
    }

    /** Draws (or removes) the pinned progress notification from the latest status. */
    static void pinned(Context c) {
        Intent svc = new Intent(c, PinService.class);
        if (!prefs(c).getBoolean("pinned", false)) {
            if (PinService.running) c.stopService(svc);
            c.getSystemService(NotificationManager.class).cancel(ID_PIN);
            if (session != null) { session.release(); session = null; }
            return;
        }
        if (PinService.running) {
            try { c.startService(svc); } catch (Exception e) { post(c, ID_PIN, buildPinned(c)); }
            return;
        }
        try { c.startForegroundService(svc); }
        catch (Exception e) { post(c, ID_PIN, buildPinned(c)); }
    }

    static final int R_STAT = 0x7f010001;

    static void alert(Context c, int id, String title, String text) {
        channels(c);
        int acc = themeAcc(prefs(c));
        Notification.Builder nb = new Notification.Builder(c, CH_REM)
                .setSmallIcon(R_STAT).setLargeIcon(largeIcon(c)).setContentTitle(title).setContentText(text)
                .setColor(acc).setAutoCancel(true).setContentIntent(openApp(c))
                .setCategory(Notification.CATEGORY_REMINDER)
                .addAction(new Notification.Action.Builder(null, "Open WaveFlow", openApp(c)).build())
                .addAction(new Notification.Action.Builder(null, "Remind me in 30 min", remIntent(c, "app.uploadplanner.SNOOZE", 9)).build());
        try {
            Notification pin = buildPinned(c);
            android.graphics.Bitmap bm = pin.extras.getParcelable(Notification.EXTRA_PICTURE);
            if (bm != null) nb.setStyle(new Notification.BigPictureStyle().bigPicture(bm).setSummaryText(text).bigLargeIcon((android.graphics.Bitmap) null));
            else nb.setStyle(new Notification.BigTextStyle().bigText(text));
            int pm = pin.extras.getInt(Notification.EXTRA_PROGRESS_MAX), pv = pin.extras.getInt(Notification.EXTRA_PROGRESS);
            if (pm > 1) nb.setProgress(pm, pv, false);
        } catch (Exception e) { nb.setStyle(new Notification.BigTextStyle().bigText(text)); }
        Notification n = nb.build();
        NotificationManager nm = c.getSystemService(NotificationManager.class);
        try { nm.notify(id, n); log(c, nm.areNotificationsEnabled() ? "Sent: " + title : "Blocked by Android (notifications off): " + title); }
        catch (SecurityException e) { log(c, "Blocked by Android: " + title); }
    }

    static int hm(String s, int def) {
        try { String[] a = s.split(":"); return Integer.parseInt(a[0]) * 60 + Integer.parseInt(a[1]); } catch (Exception e) { return def; }
    }

    /** Same spread as the PC: N reminders evenly between "from" and "to". */
    static int[] times(JSONObject rem) {
        int every = rem.optInt("every", 0);
        if (every > 0) {
            every = Math.max(30, every);
            int a = 0, b = 1439;
            if (!rem.optBoolean("allday", false)) { a = hm(rem.optString("from", "09:00"), 540); b = Math.max(a, hm(rem.optString("to", "22:00"), 1320)); }
            int n = Math.min(48, (b - a) / every + 1);
            int[] out = new int[n];
            for (int i = 0; i < n; i++) out[i] = a + i * every;
            return out;
        }
        int n = rem.optInt("count", 0);
        if (n <= 0) return new int[0];
        int a = hm(rem.optString("from", "18:00"), 1080), b = hm(rem.optString("to", "22:00"), 1320);
        if (b < a) b = a;
        int[] out = new int[n];
        for (int i = 0; i < n; i++) out[i] = Math.round(n == 1 ? a : a + i * (b - a) / (float) (n - 1));
        return out;
    }

    static String left(JSONObject st, boolean dailyOnly, String key) {
        List<String> parts = new ArrayList<>();
        JSONObject types = st.optJSONObject("types");
        JSONArray chans = st.optJSONArray("chans");
        for (int i = 0; chans != null && i < chans.length(); i++) {
            JSONObject ch = chans.optJSONObject(i);
            JSONObject m = ch == null ? null : ch.optJSONObject(key);
            if (m == null) continue;
            List<String> bits = new ArrayList<>();
            for (String t : keys(m, types)) {
                Object o = m.opt(t);
                int n = 0; String per = "day";
                if (o instanceof JSONObject) { n = ((JSONObject) o).optInt("n"); per = ((JSONObject) o).optString("per", "day"); }
                else if (o instanceof Number) n = ((Number) o).intValue();
                if (n <= 0 || (dailyOnly && !per.equals("day"))) continue;
                bits.add(n + " " + (t.equals("videos") ? (n == 1 ? "video" : "videos") : tname(types, t, n)) + (per.equals("week") ? " this week" : per.equals("month") ? " this month" : ""));
            }
            if (!bits.isEmpty()) parts.add(android.text.TextUtils.join(" and ", bits) + " on " + ch.optString("name"));
        }
        return android.text.TextUtils.join(", ", parts);
    }

    /** Called every ~15 minutes and whenever WaveFlow pushes new progress. */
    static void check(Context c) { check(c, false); }

    static String behindTxt(JSONObject st) {
        int b = 0;
        JSONArray chans = st.optJSONArray("chans");
        for (int i = 0; chans != null && i < chans.length(); i++) {
            JSONObject bh = chans.optJSONObject(i) == null ? null : chans.optJSONObject(i).optJSONObject("behind");
            if (bh == null) continue;
            java.util.Iterator<String> it = bh.keys();
            while (it.hasNext()) b += bh.optInt(it.next());
        }
        return b > 0 ? " You're " + b + " behind overall, so every extra one counts." : "";
    }

    /** Called every ~15 minutes, at each reminder time, and whenever WaveFlow pushes new progress. force = a snoozed reminder. */
    static void check(Context c, boolean force) {
        SharedPreferences p = prefs(c);
        pinned(c);
        if (!p.getBoolean("notif", true)) return;
        try {
            JSONObject st = new JSONObject(p.getString("status", "{}"));
            JSONObject rem = st.optJSONObject("rem");
            if (rem == null) rem = new JSONObject(p.getString("rem", "{}"));
            if (!rem.has("every") && !rem.has("count")) rem.put("every", 120).put("allday", false).put("from", "09:00").put("to", "23:00");
            Calendar now = Calendar.getInstance();
            int mins = now.get(Calendar.HOUR_OF_DAY) * 60 + now.get(Calendar.MINUTE);
            String today = day(now.getTime());
            Calendar y = (Calendar) now.clone(); y.add(Calendar.DAY_OF_MONTH, -1);
            String yesterday = day(y.getTime());
            boolean fresh = today.equals(st.optString("date"));
            if (mins >= hm(rem.optString("morning", "09:00"), 540) && !today.equals(p.getString("morningSent", ""))) {
                p.edit().putString("morningSent", today).apply();
                String msg = fresh ? left(st, false, "behind") : yesterday.equals(st.optString("date")) ? left(st, true, "left") : "";
                if (!msg.isEmpty()) alert(c, ID_MORNING, "Good morning. Here's the catch-up", "You're " + msg.replace(" on ", " behind on ") + ". Clear one before lunch and the day gets easier.");
            }
            JSONArray ci = st.optJSONArray("ci");
            String cs = p.getString("ciSent", "");
            if (!cs.startsWith(today)) cs = today;
            for (int i = 0; ci != null && i < ci.length(); i++) {
                int t = hm(ci.optString(i), -1);
                if (t >= 0 && mins >= t && mins < t + 90 && !cs.contains("|" + t + "|")) {
                    cs += "|" + t + "|";
                    p.edit().putString("ciSent", cs).apply();
                    if (!fresh || !left(st, false, "left").isEmpty()) alert(c, ID_CI, "Quick check-in", "What are you doing right now? Answer two quick questions and WaveFlow will find you a time to make videos.");
                }
            }
            int[] ts = times(rem);
            String sent = p.getString("remSent", "");
            if (!sent.startsWith(today)) sent = today;
            int due = -1;
            for (int t : ts) if (mins >= t && mins < t + 90 && !sent.contains("|" + t + "|")) due = t;
            if (due >= 0 || force) {
                for (int t : ts) if (t <= mins && !sent.contains("|" + t + "|")) sent += "|" + t + "|";
                p.edit().putString("remSent", sent).apply();
                String l = fresh ? left(st, false, "left") : "", msg, title;
                if (!fresh) { title = "Nothing ticked off yet today"; msg = "Open WaveFlow and get the first one going. Ten minutes is enough to start."; }
                else if (l.isEmpty()) { title = ""; msg = ""; }
                else {
                    int hrs = Math.max(0, (24 * 60 - mins) / 60);
                    title = "Still to upload today";
                    msg = l + ". About " + hrs + (hrs == 1 ? " hour" : " hours") + " left today." + behindTxt(st);
                }
                if (!msg.isEmpty()) alert(c, ID_REM, title, msg); else log(c, "Reminder time, but nothing is left today");
            }
        } catch (Exception e) { log(c, "Reminder check failed: " + e); }
    }
}
