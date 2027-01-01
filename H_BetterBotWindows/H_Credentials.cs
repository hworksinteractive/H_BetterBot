using System.Runtime.InteropServices;
using System.Text;

namespace H_BetterBot;

/// <summary>
/// The robot's password and the relay key, kept in Windows' own Credential Manager for the signed-in user
/// (Control Panel > Credential Manager > Windows Credentials lists them as "H Better Bot/...").
/// </summary>
public static class H_Credentials
{
    const int GenericType = 1;
    const int PersistLocalMachine = 2;

    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    struct Credential
    {
        public int Flags;
        public int Type;
        public string TargetName;
        public string? Comment;
        public System.Runtime.InteropServices.ComTypes.FILETIME LastWritten;
        public int CredentialBlobSize;
        public IntPtr CredentialBlob;
        public int Persist;
        public int AttributeCount;
        public IntPtr Attributes;
        public string? TargetAlias;
        public string? UserName;
    }

    [DllImport("advapi32.dll", EntryPoint = "CredWriteW", CharSet = CharSet.Unicode, SetLastError = true)]
    static extern bool CredWrite(ref Credential credential, int flags);

    [DllImport("advapi32.dll", EntryPoint = "CredReadW", CharSet = CharSet.Unicode, SetLastError = true)]
    static extern bool CredRead(string target, int type, int flags, out IntPtr credential);

    [DllImport("advapi32.dll", EntryPoint = "CredDeleteW", CharSet = CharSet.Unicode, SetLastError = true)]
    static extern bool CredDelete(string target, int type, int flags);

    [DllImport("advapi32.dll")]
    static extern void CredFree(IntPtr buffer);

    /// <summary>Empty for the normal install; a --data copy keeps its secrets under its own names.</summary>
    public static string Profile { get; set; } = "";

    static string Prefix(string name) => Profile == "" ? name : name + " " + Profile;
    public static string PasswordTarget(Uri home) => Prefix("H Better Bot") + "/" + home.Authority;
    public static string RelayKeyTarget(Uri relay) => Prefix("H Better Bot relay") + "/" + relay.Authority + relay.AbsolutePath.TrimEnd('/');

    /// <summary>False when Windows didn't store it (a company's policy may forbid that).</summary>
    public static bool Save(string target, string secret)
    {
        var blob = Encoding.Unicode.GetBytes(secret);
        var ptr = Marshal.AllocHGlobal(blob.Length);
        try
        {
            Marshal.Copy(blob, 0, ptr, blob.Length);
            var c = new Credential
            {
                Type = GenericType,
                TargetName = target,
                CredentialBlobSize = blob.Length,
                CredentialBlob = ptr,
                Persist = PersistLocalMachine,
                UserName = "H Better Bot",
            };
            return CredWrite(ref c, 0);
        }
        finally
        {
            Marshal.Copy(new byte[blob.Length], 0, ptr, blob.Length);
            Marshal.FreeHGlobal(ptr);
            Array.Clear(blob);
        }
    }

    public static string? Load(string target)
    {
        if (!CredRead(target, GenericType, 0, out var ptr)) return null;
        try
        {
            var c = Marshal.PtrToStructure<Credential>(ptr);
            if (c.CredentialBlobSize <= 0 || c.CredentialBlob == IntPtr.Zero) return null;
            var blob = new byte[c.CredentialBlobSize];
            Marshal.Copy(c.CredentialBlob, blob, 0, blob.Length);
            return Encoding.Unicode.GetString(blob);
        }
        finally
        {
            CredFree(ptr);
        }
    }

    public static void Forget(string target) => CredDelete(target, GenericType, 0);
}
