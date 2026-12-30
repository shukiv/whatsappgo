package org.whatsappgo.app;

import android.content.Context;
import android.media.MediaRecorder;
import android.os.Build;
import android.util.Log;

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
