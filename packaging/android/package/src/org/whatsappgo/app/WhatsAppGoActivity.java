package org.whatsappgo.app;

import android.content.Intent;
import android.content.res.Configuration;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.util.Log;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.VideoView;

import org.qtproject.qt.android.bindings.QtActivity;

// The app's window. It is Qt's activity with three additions: a notification
// tapped while the app is open hands its chat over (singleTop delivers it to
// onNewIntent, and getIntent() would otherwise keep returning the launch
// intent), the app knows whether it is on screen, so a message that arrives
// while the reader is looking at it does not also ring, and the logo's
// animation covers the seconds the window takes to load at each start.
public class WhatsAppGoActivity extends QtActivity
{
    // The animation moves for about 1.4 s, then holds on the finished logo.
    private static final long INTRO_MINIMUM_MS = 1500;
    private static volatile WhatsAppGoActivity current;
    // Set once the window has drawn, by main.cpp through windowReady().
    private static volatile boolean drawn;
    private FrameLayout intro;
    private VideoView introVideo;
    private boolean introPlayed;

    @Override
    public void onCreate(Bundle savedInstanceState)
    {
        // Before Qt starts, which can draw and call windowReady() at once.
        current = this;
        super.onCreate(savedInstanceState);
        // Not when the activity is only made again, as after a change of
        // configuration: the reader is already in the app.
        if (savedInstanceState == null)
            showIntro();
    }

    @Override
    protected void onDestroy()
    {
        if (current == this)
            current = null;
        super.onDestroy();
    }

    // The window (main.cpp) calls this once it has drawn its first frame.
    public static void windowReady()
    {
        drawn = true;
        WhatsAppGoActivity activity = current;
        if (activity != null)
            activity.runOnUiThread(activity::maybeEndIntro);
    }

    private void showIntro()
    {
        // With animations turned off in the system settings, none is played.
        if (Settings.Global.getFloat(getContentResolver(), Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f) {
            Log.i("whatsappgo", "whatsappgo: intro skipped, animations are off");
            return;
        }
        boolean dark = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK)
            == Configuration.UI_MODE_NIGHT_YES;
        int video = getResources().getIdentifier(dark ? "intro_dark" : "intro_light", "raw", getPackageName());
        if (video == 0)
            return;
        intro = new FrameLayout(this);
        // The colour each video's background decodes to, so no edge shows.
        intro.setBackgroundColor(dark ? 0xFF0A0F15 : 0xFFFFFFFF);
        intro.setContentDescription("WhatsAppGo");
        // A tap ends it at once.
        intro.setOnClickListener(tapped -> endIntro());
        introVideo = new VideoView(this);
        introVideo.setVideoURI(Uri.parse("android.resource://" + getPackageName() + "/" + video));
        // A video that cannot play leaves the plain background until the
        // window is ready, rather than an error dialog.
        introVideo.setOnErrorListener((player, what, extra) -> true);
        int width = Math.round(getResources().getDisplayMetrics().widthPixels * 0.75f);
        intro.addView(introVideo, new FrameLayout.LayoutParams(width, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER));
        addContentView(intro, new ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        introVideo.start();
        Log.i("whatsappgo", "whatsappgo: intro shown");
        new Handler(Looper.getMainLooper()).postDelayed(() -> {
            introPlayed = true;
            maybeEndIntro();
        }, INTRO_MINIMUM_MS);
    }

    // It stays until it has played and the window has something to show.
    private void maybeEndIntro()
    {
        if (introPlayed && drawn)
            endIntro();
    }

    private void endIntro()
    {
        final View gone = intro;
        final VideoView video = introVideo;
        if (gone == null)
            return;
        intro = null;
        introVideo = null;
        Log.i("whatsappgo", "whatsappgo: intro ended");
        gone.animate().alpha(0f).setDuration(200).withEndAction(() -> {
            video.stopPlayback();
            if (gone.getParent() instanceof ViewGroup)
                ((ViewGroup) gone.getParent()).removeView(gone);
        });
    }

    @Override
    protected void onNewIntent(Intent intent)
    {
        super.onNewIntent(intent);
        setIntent(intent);
    }

    @Override
    protected void onResume()
    {
        super.onResume();
        Notifications.setAppVisible(this, true);
    }

    @Override
    protected void onPause()
    {
        Notifications.setAppVisible(this, false);
        super.onPause();
    }
}
