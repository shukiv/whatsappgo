package org.whatsappgo.app;

import android.content.Intent;
import android.content.res.Configuration;
import android.media.MediaPlayer;
import android.net.Uri;
import android.os.Bundle;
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
// animation covers the time the window takes to load at each start, and no
// more: it ends as soon as the window has drawn.
public class WhatsAppGoActivity extends QtActivity
{
    private static volatile WhatsAppGoActivity current;
    // Set once the window has drawn, by main.cpp through windowReady().
    private static volatile boolean drawn;
    private FrameLayout intro;
    private VideoView introVideo;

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
            activity.runOnUiThread(activity::endIntro);
    }

    private void showIntro()
    {
        // With animations turned off in the system settings, none is played.
        if (Settings.Global.getFloat(getContentResolver(), Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f) {
            Log.i("whatsappgo", "whatsappgo: intro skipped, animations are off");
            return;
        }
        // The app was already running: its window is drawn and there is
        // nothing to wait for.
        if (drawn) {
            Log.i("whatsappgo", "whatsappgo: intro skipped, the window is already drawn");
            return;
        }
        boolean dark = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK)
            == Configuration.UI_MODE_NIGHT_YES;
        int video = getResources().getIdentifier(dark ? "intro_dark" : "intro_light", "raw", getPackageName());
        if (video == 0)
            return;
        // The colour each video's background decodes to, so no edge shows.
        final int background = dark ? 0xFF0A0F15 : 0xFFFFFFFF;
        intro = new FrameLayout(this);
        intro.setBackgroundColor(background);
        intro.setContentDescription("WhatsAppGo");
        // It ends when the window has drawn. A tap cannot make that sooner,
        // and ending it early only showed an empty window; it is taken here
        // so it does not reach the window below.
        intro.setClickable(true);
        final VideoView player = new VideoView(this);
        introVideo = player;
        player.setVideoURI(Uri.parse("android.resource://" + getPackageName() + "/" + video));
        // A video's surface is black until its first frame. The background
        // covers it until then, so a light start never flashes black.
        player.setBackgroundColor(background);
        player.setOnInfoListener((media, what, extra) -> {
            if (what == MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START)
                player.setBackground(null);
            return false;
        });
        // A video that cannot play leaves the plain background until the
        // window is ready, rather than an error dialog.
        player.setOnErrorListener((media, what, extra) -> true);
        int width = Math.round(getResources().getDisplayMetrics().widthPixels * 0.75f);
        intro.addView(introVideo, new FrameLayout.LayoutParams(width, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER));
        addContentView(intro, new ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        player.start();
        Log.i("whatsappgo", "whatsappgo: intro shown");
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
