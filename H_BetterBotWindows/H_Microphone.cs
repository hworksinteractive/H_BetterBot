using System.ComponentModel;
using System.Runtime.InteropServices;
using Microsoft.Win32;

namespace H_BetterBot;

/// <summary>
/// One of the PC's microphones: 16-bit mono sound at 16 kHz, 40 ms at a time. Runs from its creation to Dispose on a
/// thread of its own.
/// </summary>
public sealed class H_Microphone : IDisposable
{
    const int Rate = 16000, PieceBytes = Rate / 25 * 2, Pieces = 8;
    const int DefaultDevice = -1, CallbackEvent = 0x50000, DefaultForCalls = 0x10, HeaderDone = 1, NoDriver = 6, BadDevice = 2;
    const int AskId = 0x811, AskIdSize = 0x812;

    readonly Action<byte[]> hear;
    readonly Action<string> lost;
    readonly AutoResetEvent filled = new(false);
    readonly nint[] headers = new nint[Pieces];
    readonly nint device;
    volatile bool closing;

    public sealed record Device(string Id, string Name);

    /// <summary>What Windows can record from, as it names them: "Microphone (Webcam C600)".</summary>
    public static List<Device> All()
    {
        var all = new List<Device>();
        for (var i = 0; i < waveInGetNumDevs(); i++)
            if (IdOf(i) is { } id) all.Add(new Device(id, NameOf(id) ?? "Microphone " + (i + 1)));
        return [.. all.OrderBy(d => d.Name, StringComparer.CurrentCultureIgnoreCase)];
    }

    static string? IdOf(int device)
    {
        if (waveInMessage(device, AskIdSize, out var size, 0) != 0 || size <= 2) return null;
        var id = new char[size / 2];
        return waveInMessage(device, AskId, id, size) == 0 ? new string(id).TrimEnd('\0') : null;
    }

    /// <summary>The old sound functions cut a name after 31 letters, so it is read where Windows keeps it.</summary>
    static string? NameOf(string id)
    {
        using var key = Registry.LocalMachine.OpenSubKey(@"SOFTWARE\Microsoft\Windows\CurrentVersion\MMDevices\Audio\Capture\" + id[(id.LastIndexOf('.') + 1)..] + @"\Properties");
        var what = key?.GetValue("{a45c254e-df1c-4efd-8020-67d146a850e0},2") as string;
        var device = key?.GetValue("{b3f8fa53-0004-438e-9003-51a46e139bfc},6") as string;
        return what == null ? device : device == null ? what : $"{what} ({device})";
    }

    /// <summary>
    /// Opens a microphone by its id; null, or one that isn't plugged in, = the one Windows uses for calls. [hear] gets the sound and [lost] a sentence when the microphone goes away, both on the
    /// microphone's thread. Throws Win32Exception with a sentence for the user.
    /// </summary>
    public H_Microphone(string? id, Action<byte[]> hear, Action<string> lost)
    {
        this.hear = hear;
        this.lost = lost;
        var format = new WaveFormat { Tag = 1, Channels = 1, SamplesPerSec = Rate, AvgBytesPerSec = Rate * 2, BlockAlign = 2, BitsPerSample = 16 };
        var count = waveInGetNumDevs();
        var chosen = id == null ? DefaultDevice : Enumerable.Range(0, count).FirstOrDefault(i => IdOf(i) == id, DefaultDevice);
        var error = count == 0 ? BadDevice
            : waveInOpen(out device, chosen, in format, filled.SafeWaitHandle.DangerousGetHandle(), 0, CallbackEvent | (chosen == DefaultDevice ? DefaultForCalls : 0));
        if (error != 0)
        {
            filled.Dispose();
            throw new Win32Exception(error, error is BadDevice or NoDriver
                ? "No microphone found on this PC."
                : "The microphone could not be opened. Look in Windows under Settings > Privacy & security > Microphone.");
        }
        for (var i = 0; i < Pieces; i++)
        {
            // the header and its sound in one block, which Windows keeps writing to until the device is closed
            headers[i] = Marshal.AllocHGlobal(Marshal.SizeOf<WaveHeader>() + PieceBytes);
            Marshal.StructureToPtr(new WaveHeader { Data = headers[i] + Marshal.SizeOf<WaveHeader>(), Length = PieceBytes }, headers[i], false);
            waveInPrepareHeader(device, headers[i], Marshal.SizeOf<WaveHeader>());
            waveInAddBuffer(device, headers[i], Marshal.SizeOf<WaveHeader>());
        }
        waveInStart(device);
        new Thread(Run) { IsBackground = true, Name = "Microphone" }.Start();
    }

    public void Dispose()
    {
        closing = true;
        filled.Set();
    }

    void Run()
    {
        var next = 0;
        while (!closing)
        {
            if (!filled.WaitOne(3000))
            {
                lost("The microphone stopped sending sound.");
                break;
            }
            while (!closing && Marshal.PtrToStructure<WaveHeader>(headers[next]) is { } piece && (piece.Flags & HeaderDone) != 0)
            {
                var sound = new byte[piece.Recorded];
                Marshal.Copy(piece.Data, sound, 0, sound.Length);
                if (sound.Length > 0) hear(sound);
                if (waveInAddBuffer(device, headers[next], Marshal.SizeOf<WaveHeader>()) != 0)
                {
                    lost("The microphone was disconnected.");
                    closing = true;
                }
                next = (next + 1) % Pieces;
            }
        }
        waveInReset(device); // gives all the buffers back
        foreach (var header in headers)
        {
            waveInUnprepareHeader(device, header, Marshal.SizeOf<WaveHeader>());
            Marshal.FreeHGlobal(header);
        }
        waveInClose(device);
    }

    [StructLayout(LayoutKind.Sequential, Pack = 2)]
    struct WaveFormat
    {
        public short Tag, Channels;
        public int SamplesPerSec, AvgBytesPerSec;
        public short BlockAlign, BitsPerSample, ExtraSize;
    }

    [StructLayout(LayoutKind.Sequential)]
    struct WaveHeader
    {
        public nint Data;
        public int Length, Recorded;
        public nint User;
        public int Flags, Loops;
        public nint Next, Reserved;
    }

    [DllImport("winmm.dll")] static extern int waveInGetNumDevs();
    [DllImport("winmm.dll")] static extern int waveInMessage(nint device, int message, out int size, nint unused);
    [DllImport("winmm.dll", CharSet = CharSet.Unicode)] static extern int waveInMessage(nint device, int message, [Out] char[] id, nint size);
    [DllImport("winmm.dll")] static extern int waveInOpen(out nint device, int id, in WaveFormat format, nint callback, nint instance, int flags);
    [DllImport("winmm.dll")] static extern int waveInPrepareHeader(nint device, nint header, int size);
    [DllImport("winmm.dll")] static extern int waveInUnprepareHeader(nint device, nint header, int size);
    [DllImport("winmm.dll")] static extern int waveInAddBuffer(nint device, nint header, int size);
    [DllImport("winmm.dll")] static extern int waveInStart(nint device);
    [DllImport("winmm.dll")] static extern int waveInReset(nint device);
    [DllImport("winmm.dll")] static extern int waveInClose(nint device);
}
