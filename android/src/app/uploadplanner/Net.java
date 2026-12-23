package app.uploadplanner;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.security.MessageDigest;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import javax.net.ssl.HostnameVerifier;
import javax.net.ssl.HttpsURLConnection;
import javax.net.ssl.SSLContext;
import javax.net.ssl.SSLSession;
import javax.net.ssl.TrustManager;
import javax.net.ssl.X509TrustManager;

/** HTTPS to WaveFlow on the PC, locked to that PC's own certificate. */
final class Net {
    static final int PORT = 8789;

    static String hex(byte[] b) {
        StringBuilder s = new StringBuilder();
        for (byte x : b) s.append(String.format("%02x", x & 0xff));
        return s.toString();
    }

    static byte[] sha256(byte[] b) throws Exception {
        return MessageDigest.getInstance("SHA-256").digest(b);
    }

    static String base(String host) {
        String h = host.trim();
        if (h.startsWith("[") || h.indexOf(':') < 0) h = h + ":" + PORT;
        return "https://" + h;
    }

    /** Accepts exactly one certificate: the pinned one (or, while pairing, remembers whatever is shown). */
    static final class Pin implements X509TrustManager {
        final String want; byte[] seen;
        Pin(String want) { this.want = want; }
        public void checkClientTrusted(X509Certificate[] c, String a) throws CertificateException { throw new CertificateException(); }
        public void checkServerTrusted(X509Certificate[] c, String a) throws CertificateException {
            try {
                seen = sha256(c[0].getEncoded());
            } catch (Exception e) { throw new CertificateException(e); }
            if (want != null && !hex(seen).equals(want)) throw new CertificateException("not your PC");
        }
        public X509Certificate[] getAcceptedIssuers() { return new X509Certificate[0]; }
    }

    static HttpsURLConnection open(String url, Pin pin, String key, int timeout) throws Exception {
        SSLContext ctx = SSLContext.getInstance("TLS");
        ctx.init(null, new TrustManager[]{pin}, null);
        HttpsURLConnection c = (HttpsURLConnection) new URL(url).openConnection();
        c.setSSLSocketFactory(ctx.getSocketFactory());
        c.setHostnameVerifier(new HostnameVerifier() {
            // The certificate itself is checked against the pin above, so the name doesn't matter.
            public boolean verify(String h, SSLSession s) { return true; }
        });
        c.setConnectTimeout(timeout);
        c.setReadTimeout(timeout * 2);
        c.setUseCaches(false);
        if (key != null) c.setRequestProperty("X-Planner-Key", key);
        return c;
    }

    static String read(HttpURLConnection c) throws Exception {
        int code = c.getResponseCode();
        if (code != 200) throw new Exception("HTTP " + code);
        InputStream in = c.getInputStream();
        ByteArrayOutputStream o = new ByteArrayOutputStream();
        byte[] b = new byte[8192];
        int n;
        while ((n = in.read(b)) > 0) o.write(b, 0, n);
        in.close();
        return o.toString("UTF-8");
    }

    static String get(String host, String path, String pin, String key, int timeout) throws Exception {
        HttpsURLConnection c = open(base(host) + path, new Pin(pin), key, timeout);
        try { return read(c); } finally { c.disconnect(); }
    }

    static String post(String host, String path, String body, String pin, String key, int timeout) throws Exception {
        HttpsURLConnection c = open(base(host) + path, new Pin(pin), key, timeout);
        try {
            c.setDoOutput(true);
            c.setRequestMethod("POST");
            c.setRequestProperty("Content-Type", "application/json");
            OutputStream o = c.getOutputStream();
            o.write(body.getBytes("UTF-8"));
            o.close();
            return read(c);
        } finally { c.disconnect(); }
    }

    /** Pairing: returns the PC's certificate fingerprint if it proves it knows this code, null if the code is wrong. Throws if unreachable. */
    static String pair(String host, String key) throws Exception {
        Pin p = new Pin(null);
        HttpsURLConnection c = open(base(host) + "/api/pair", p, null, 4000);
        String body;
        try { body = read(c); } finally { c.disconnect(); }
        if (p.seen == null) throw new Exception("no certificate");
        Mac m = Mac.getInstance("HmacSHA256");
        m.init(new SecretKeySpec(key.getBytes("UTF-8"), "HmacSHA256"));
        String proof = hex(m.doFinal(p.seen));
        String got = new org.json.JSONObject(body).optString("proof");
        return MessageDigest.isEqual(proof.getBytes(), got.getBytes()) ? hex(p.seen) : null;
    }

    static String cleanKey(String k) { return k.toUpperCase().replaceAll("[^A-Z0-9]", ""); }
}
