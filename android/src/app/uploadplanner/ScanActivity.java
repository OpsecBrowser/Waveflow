package app.uploadplanner;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Color;
import android.hardware.Camera;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.view.Gravity;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;
import android.view.Window;
import android.widget.FrameLayout;
import android.widget.TextView;
import com.google.zxing.BarcodeFormat;
import com.google.zxing.BinaryBitmap;
import com.google.zxing.DecodeHintType;
import com.google.zxing.PlanarYUVLuminanceSource;
import com.google.zxing.Result;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import java.util.EnumMap;
import java.util.Collections;
import java.util.List;
import java.util.Map;

/** A small QR scanner: point the camera at the code on your PC and it pairs. */
@SuppressWarnings("deprecation")
public class ScanActivity extends Activity implements SurfaceHolder.Callback, Camera.PreviewCallback {
    private Camera cam;
    private HandlerThread worker;
    private Handler bg;
    private volatile boolean busy = false, done = false;
    private final QRCodeReader reader = new QRCodeReader();
    private final Map<DecodeHintType, Object> hints = new EnumMap<>(DecodeHintType.class);

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        requestWindowFeature(Window.FEATURE_NO_TITLE);
        getWindow().setStatusBarColor(Color.BLACK);
        hints.put(DecodeHintType.POSSIBLE_FORMATS, Collections.singletonList(BarcodeFormat.QR_CODE));
        hints.put(DecodeHintType.TRY_HARDER, Boolean.TRUE);
        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        SurfaceView sv = new SurfaceView(this);
        sv.getHolder().addCallback(this);
        root.addView(sv);
        View frame = new View(this);
        android.graphics.drawable.GradientDrawable gd = new android.graphics.drawable.GradientDrawable();
        gd.setStroke((int) (3 * getResources().getDisplayMetrics().density), Color.parseColor("#f2b66d"));
        gd.setCornerRadius(24 * getResources().getDisplayMetrics().density);
        frame.setBackground(gd);
        int side = (int) (Math.min(getResources().getDisplayMetrics().widthPixels, getResources().getDisplayMetrics().heightPixels) * 0.7);
        root.addView(frame, new FrameLayout.LayoutParams(side, side, Gravity.CENTER));
        TextView t = new TextView(this);
        t.setText("Point at the QR code on your PC\n(Settings → Phone and PC)");
        t.setTextColor(Color.WHITE);
        t.setTextSize(17);
        t.setGravity(Gravity.CENTER);
        t.setBackgroundColor(0x99120d18);
        int p = (int) (16 * getResources().getDisplayMetrics().density);
        t.setPadding(p, p, p, p);
        root.addView(t, new FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM));
        setContentView(root);
        worker = new HandlerThread("qr");
        worker.start();
        bg = new Handler(worker.getLooper());
    }

    public void surfaceCreated(SurfaceHolder h) {
        try {
            cam = Camera.open();
            if (cam == null) { fail(); return; }
            Camera.Parameters ps = cam.getParameters();
            List<String> fm = ps.getSupportedFocusModes();
            if (fm != null && fm.contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE)) ps.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
            else if (fm != null && fm.contains(Camera.Parameters.FOCUS_MODE_AUTO)) ps.setFocusMode(Camera.Parameters.FOCUS_MODE_AUTO);
            Camera.Size best = null;
            for (Camera.Size s : ps.getSupportedPreviewSizes()) {
                if (s.width <= 1920 && (best == null || s.width * s.height > best.width * best.height)) best = s;
            }
            if (best != null) ps.setPreviewSize(best.width, best.height);
            cam.setParameters(ps);
            cam.setDisplayOrientation(90);
            cam.setPreviewDisplay(h);
            cam.setPreviewCallback(this);
            cam.startPreview();
        } catch (Exception e) { fail(); }
    }

    public void surfaceChanged(SurfaceHolder h, int f, int w, int ht) { }

    public void surfaceDestroyed(SurfaceHolder h) { stop(); }

    public void onPreviewFrame(final byte[] data, Camera c) {
        if (busy || done || cam == null) return;
        busy = true;
        final Camera.Size s = c.getParameters().getPreviewSize();
        bg.post(new Runnable() {
            public void run() {
                try {
                    PlanarYUVLuminanceSource src = new PlanarYUVLuminanceSource(data, s.width, s.height, 0, 0, s.width, s.height, false);
                    Result r = reader.decode(new BinaryBitmap(new HybridBinarizer(src)), hints);
                    final String txt = r.getText();
                    if (txt != null && txt.startsWith("uplanner://pair")) {
                        done = true;
                        runOnUiThread(new Runnable() {
                            public void run() {
                                setResult(RESULT_OK, new Intent().putExtra("link", txt));
                                finish();
                            }
                        });
                    }
                } catch (Exception e) {
                    // no code in this frame yet
                } finally {
                    reader.reset();
                    busy = false;
                }
            }
        });
    }

    private void fail() {
        setResult(RESULT_CANCELED, new Intent().putExtra("error", "camera"));
        finish();
    }

    private void stop() {
        if (cam != null) {
            try { cam.setPreviewCallback(null); cam.stopPreview(); cam.release(); } catch (Exception e) { }
            cam = null;
        }
    }

    @Override
    protected void onPause() { super.onPause(); stop(); if (!isFinishing()) finish(); }

    @Override
    protected void onDestroy() { super.onDestroy(); stop(); worker.quitSafely(); }
}
