package nl.jukebox.party;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.os.Bundle;
import android.text.InputType;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowManager;
import android.webkit.PermissionRequest;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.EditText;
import android.widget.LinearLayout;

public class MainActivity extends Activity {
    private WebView web;
    private SharedPreferences prefs;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        prefs = getSharedPreferences("jukebox", MODE_PRIVATE);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);

        web = new WebView(this);
        web.setBackgroundColor(Color.BLACK);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setLoadWithOverviewMode(true);
        s.setUseWideViewPort(true);
        web.setWebViewClient(new WebViewClient());
        web.setWebChromeClient(new WebChromeClient() {
            @Override public void onPermissionRequest(final PermissionRequest req) {
                runOnUiThread(new Runnable(){ public void run(){ req.grant(req.getResources()); }});
            }
        });
        setContentView(web);
        hideBars();

        String url = prefs.getString("url", null);
        if (url == null) askUrl(); else web.loadUrl(url);
    }

    private void hideBars() {
        web.setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
            | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
            | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
            | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
    }

    private void askUrl() {
        final EditText ip = new EditText(this);
        ip.setInputType(InputType.TYPE_CLASS_TEXT);
        ip.setHint("192.168.1.10:8765");
        String cur = prefs.getString("url", "");
        if (!cur.isEmpty()) ip.setText(cur.replace("http://","").replace("/",""));
        LinearLayout wrap = new LinearLayout(this);
        wrap.setPadding(48, 24, 48, 8);
        wrap.addView(ip, new LinearLayout.LayoutParams(-1, -2));

        new AlertDialog.Builder(this)
            .setTitle("Party JukeBox 🎉")
            .setMessage("Vul het adres van de jukebox-server in (staat in het zwarte venster op de pc). De app toont alleen beeld; het geluid blijft op de pc.")
            .setView(wrap)
            .setCancelable(false)
            .setPositiveButton("Verbinden", (d, w) -> {
                String v = ip.getText().toString().trim()
                    .replace("http://", "").replace("https://", "");
                while (v.endsWith("/")) v = v.substring(0, v.length()-1);
                if (v.isEmpty()) { askUrl(); return; }
                if (!v.contains(":")) v = v + ":8765";
                String url;
                if (v.contains("/")) url = "http://" + v;      // eigen pad (bijv. remote.html)
                else url = "http://" + v + "/display";          // standaard: alleen beeld
                prefs.edit().putString("url", url).apply();
                web.loadUrl(url);
            }).show();
    }

    @Override
    public boolean onKeyDown(int code, KeyEvent ev) {
        if (code == KeyEvent.KEYCODE_MENU || code == KeyEvent.KEYCODE_SETTINGS) { askUrl(); return true; }
        if (code == KeyEvent.KEYCODE_BACK) {
            if (web.canGoBack()) { web.goBack(); return true; }
        }
        // TV-afstandsbediening: media-toetsen doorsturen naar de pagina
        if (code == KeyEvent.KEYCODE_MEDIA_NEXT || code == KeyEvent.KEYCODE_MEDIA_FAST_FORWARD) { js("next()"); return true; }
        if (code == KeyEvent.KEYCODE_MEDIA_PREVIOUS || code == KeyEvent.KEYCODE_MEDIA_REWIND) { js("prev()"); return true; }
        if (code == KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE || code == KeyEvent.KEYCODE_MEDIA_PLAY || code == KeyEvent.KEYCODE_MEDIA_PAUSE) { js("togglePlay()"); return true; }
        return super.onKeyDown(code, ev);
    }

    private void js(String call) {
        web.evaluateJavascript("try{" + call + "}catch(e){}", null);
    }

    @Override public void onWindowFocusChanged(boolean f){ super.onWindowFocusChanged(f); if(f) hideBars(); }
    @Override protected void onDestroy(){ if(web!=null)web.destroy(); super.onDestroy(); }
}
