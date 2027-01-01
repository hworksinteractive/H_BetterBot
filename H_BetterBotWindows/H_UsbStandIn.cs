namespace H_BetterBot;

/// <summary>
/// Development and tests (--usb-stand-in FOLDER): a folder plays the USB stick. It is listed like one and "erased" by
/// emptying it; nothing touches a disk.
/// </summary>
public static class H_UsbStandIn
{
    /// <summary>
    /// The folder as a stick. [format] plays what it is formatted as: FAT32, NTFS, exFAT, GPT (FAT32 on GPT), BIG (a 64 GB
    /// stick as it comes: one 60 GB exFAT partition) or none.
    /// </summary>
    public static H_Stick Stick(string folder, string format)
    {
        Directory.CreateDirectory(folder);
        var entries = H_UsbStick.Entries(folder).ToList();
        var used = entries.Sum(e => File.Exists(e) ? new FileInfo(e).Length : Directory.EnumerateFiles(e, "*", SearchOption.AllDirectories).Sum(f => new FileInfo(f).Length));
        var none = format == "none";
        var size = format == "BIG" ? 64L << 30 : 8L << 30;
        var fs = none ? "" : format == "GPT" ? "FAT32" : format == "BIG" ? "exFAT" : format;
        var style = none ? "" : format == "GPT" ? "GPT" : "MBR";
        return new H_Stick("stand-in", -1, "Stand-in stick (test)", size, none ? [] : ["T"], none ? "" : "TEST", none ? 0 : used, none || entries.Count == 0,
            style == "MBR" && fs == "FAT32" && H_UsbStick.HoldsOnlyTheZip(folder), null, style, none ? 0 : 1, none ? 0 : size - (4L << 30), fs,
            !none && H_UsbStick.OnlyRobotFiles(folder), none ? [] : H_UsbStick.ExtraEntries(folder)?.ToArray() ?? []);
    }

    /// <summary>The erase and the copy; [fail] makes one step fail the way the real one can (erase, copy, check, gone).</summary>
    public static async Task PrepareAsync(string folder, string zip, bool refuse, string? fail, Action<H_StickStep> step)
    {
        await Task.Delay(600);
        if (refuse) throw new H_StickException(H_StickEraser.Refused);
        if (fail == "gone") throw new H_StickException(H_StickEraser.Gone);
        step(H_StickStep.Erase);
        if (fail == "erase")
        {
            await Task.Delay(800);
            throw new H_StickException(H_StickEraser.NotErased);
        }
        foreach (var e in Directory.EnumerateFileSystemEntries(folder))
        {
            if (Directory.Exists(e)) Directory.Delete(e, true);
            else File.Delete(e);
        }
        // Windows makes this folder on every freshly formatted stick it mounts
        File.WriteAllText(Path.Combine(Directory.CreateDirectory(Path.Combine(folder, "System Volume Information")).FullName, "WPSettings.dat"), "stand-in");
        await Task.Delay(1200);
        step(H_StickStep.Copy);
        if (fail == "copy") throw new IOException("stand-in copy failed");
        var copy = H_UsbStick.WriteZip(folder, zip);
        await Task.Delay(800);
        step(H_StickStep.Check);
        // a failed check is a copy that came out wrong, as on a faulty stick
        if (fail == "check") File.AppendAllText(copy, "damaged");
        if (!H_UsbStick.IsTheZip(copy)) throw new H_StickException(H_UsbStick.FaultyCopy);
        H_UsbStick.TidyForRobot(folder);
        await Task.Delay(500);
    }

    /// <summary>The copy alone, for a stick the user formatted.</summary>
    public static async Task CopyAsync(string folder, string zip, string? fail, Action<H_StickStep> step)
    {
        if (fail == "copy")
        {
            step(H_StickStep.Copy);
            throw new IOException("stand-in copy failed");
        }
        if (fail == "check")
        {
            step(H_StickStep.Check);
            throw new H_StickException(H_UsbStick.FaultyCopy);
        }
        await H_UsbStick.CopyAsync(folder, zip, step);
    }
}
