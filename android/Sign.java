import com.android.apksig.ApkSigner;
import java.io.*;
import java.security.*;
import java.security.cert.X509Certificate;
import java.util.*;
public class Sign {
  public static void main(String[] a) throws Exception {
    char[] pass = System.getenv("WF_KEY_PASS").toCharArray();
    KeyStore ks = KeyStore.getInstance("PKCS12");
    try (InputStream in = new FileInputStream(a[0])) { ks.load(in, pass); }
    PrivateKey k = (PrivateKey) ks.getKey("planner", pass);
    X509Certificate c = (X509Certificate) ks.getCertificate("planner");
    ApkSigner.SignerConfig sc = new ApkSigner.SignerConfig.Builder("planner", k, Collections.singletonList(c)).build();
    new ApkSigner.Builder(Collections.singletonList(sc)).setInputApk(new File(a[1])).setOutputApk(new File(a[2]))
      .setMinSdkVersion(26).setV1SigningEnabled(false).setV2SigningEnabled(true).build().sign();
    System.out.println("signed");
  }
}
