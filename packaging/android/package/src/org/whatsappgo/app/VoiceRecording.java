package org.whatsappgo.app;

import android.app.Activity;
import android.content.Context;
import android.media.MediaRecorder;
import android.os.Build;
import android.util.Log;
import android.view.HapticFeedbackConstants;
import android.view.View;

// Records voice messages as Ogg Opus, which WhatsApp's apps require. Qt's
// recorder on Android has no Opus encoder and wrote Ogg FLAC, which they
// drop. Android's own recorder makes Ogg Opus from Android 10 on.
public final class VoiceRecording
{
    private static MediaRecorder recorder;

    private VoiceRecording() {}

    public static boolean available()
    {
        return Build.VERSION.SDK_INT >= 29;
    }

    public static synchronized boolean start(Context context, String path)
    {
        if (Build.VERSION.SDK_INT < 29)
            return false;
        stop();
        MediaRecorder next = Build.VERSION.SDK_INT >= 31 ? new MediaRecorder(context) : new MediaRecorder();
        try {
            next.setAudioSource(MediaRecorder.AudioSource.MIC);
            next.setOutputFormat(MediaRecorder.OutputFormat.OGG);
            next.setAudioEncoder(MediaRecorder.AudioEncoder.OPUS);
            // WhatsApp's own voice messages: one channel at 16 kHz.
            next.setAudioChannels(1);
            next.setAudioSamplingRate(16000);
            next.setAudioEncodingBitRate(24000);
            next.setOutputFile(path);
            next.prepare();
            next.start();
        } catch (Exception e) {
            Log.w("WhatsAppGo", "the voice recording did not start: " + e);
            next.release();
            return false;
        }
        recorder = next;
        return true;
    }

    // Pause and resume keep one file, as if nothing happened in between.
    public static synchronized boolean pause()
    {
        if (recorder == null)
            return false;
        try {
            recorder.pause();
            return true;
        } catch (RuntimeException e) {
            Log.w("WhatsAppGo", "the voice recording did not pause: " + e);
            return false;
        }
    }

    public static synchronized boolean resume()
    {
        if (recorder == null)
            return false;
        try {
            recorder.resume();
            return true;
        } catch (RuntimeException e) {
            Log.w("WhatsAppGo", "the voice recording did not resume: " + e);
            return false;
        }
    }

    // The loudest sample since the last call, from 0 to 1, for the live
    // waveform.
    public static synchronized float level()
    {
        if (recorder == null)
            return 0;
        try {
            return Math.min(1f, recorder.getMaxAmplitude() / 32767f);
        } catch (RuntimeException e) {
            return 0;
        }
    }

    // The tick WhatsApp's app gives when a recording starts, locks or is
    // thrown away. It needs no permission.
    public static void haptic(Context context)
    {
        if (!(context instanceof Activity))
            return;
        final Activity activity = (Activity) context;
        activity.runOnUiThread(() -> {
            View view = activity.getWindow().getDecorView();
            view.performHapticFeedback(HapticFeedbackConstants.KEYBOARD_TAP);
        });
    }

    // True when a recording was finished into its file. A stop straight
    // after the start has nothing to finish, and Android throws.
    public static synchronized boolean stop()
    {
        if (recorder == null)
            return false;
        try {
            recorder.stop();
            return true;
        } catch (RuntimeException e) {
            Log.w("WhatsAppGo", "the voice recording did not finish: " + e);
            return false;
        } finally {
            recorder.release();
            recorder = null;
        }
    }
}
