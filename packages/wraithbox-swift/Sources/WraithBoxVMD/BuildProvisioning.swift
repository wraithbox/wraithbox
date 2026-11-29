// The values of the build VM's provisioning options, which create the
// guest admin user and turn Remote Login on for the build's one SSH
// session (S06-02-image-build, "Provisioning stages"; S15-04-guest-admin,
// "The guest admin user"). Only the build slot sets them, after
// ProvisioningCheck (SEC12-least-privilege). The password comes from the
// build password pipe (ProvisioningInput).

/// The fixed provisioning options of the build VM, besides the password.
public enum BuildProvisioning {
    /// The guest admin user (S15-04-guest-admin).
    public static let username = "wbadmin"
    /// The user's full name, which macOS shows in its lists of users.
    public static let fullName = "Wraith Box admin"
    /// Never on: the image has no automatic login (S15-04-guest-admin,
    /// "Not readable in the image").
    public static let logsInAutomatically = false
    /// The build's one SSH session needs Remote Login. The build turns it
    /// off again before sealing (S06-02-image-build, "Provisioning
    /// stages").
    public static let enablesRemoteLogin = true
}
