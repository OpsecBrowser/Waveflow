package app.uploadplanner;

import android.app.Notification;
import android.app.Service;
import android.content.Intent;
import android.os.Build;
import android.os.IBinder;

/** Keeps the pinned progress notification in place, so it can't be swiped away. */
public class PinService extends Service {
    static volatile boolean running = false;

    @Override public IBinder onBind(Intent i) { return null; }

    @Override
    public int onStartCommand(Intent i, int flags, int id) {
        if (!Notifier.prefs(this).getBoolean("pinned", false)) {
            running = false;
            stopForeground(true);
            stopSelf();
            return START_NOT_STICKY;
        }
        Notification n = Notifier.buildPinned(this);
        try {
            if (Build.VERSION.SDK_INT >= 34) startForeground(Notifier.ID_PIN, n, 0x40000000 /* special use */);
            else startForeground(Notifier.ID_PIN, n);
            running = true;
        } catch (Exception e) {
            running = false;
            Notifier.post(this, Notifier.ID_PIN, n);
            stopSelf();
            return START_NOT_STICKY;
        }
        return START_STICKY;
    }

    @Override
    public void onDestroy() { running = false; super.onDestroy(); }
}
