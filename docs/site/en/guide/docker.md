# Docker and app stores

![The Docker app catalog showing categories and deployment controls](../../../screenshots/en/docker-app-store.webp)

## Deploy from the app catalog

1. In **Docker → App store**, search for an app and choose **Deploy**. Check the host port, data paths, and dependencies listed in its template.
2. Prepare database and cache instances when required. WordPress, Halo, and Nextcloud use panel MySQL. Dify and Immich need a dedicated PostgreSQL database, a vector extension, and panel Redis. Dify also needs a separate plugin database.
3. Submit and review the job log for image pulls, container startup, and initialization. To use a domain or HTTPS, [configure a reverse proxy and certificate](websites.md) under **Websites**.
4. In **Docker → Containers**, check status, port mappings, resource usage, and logs. Test the service using its actual address.

Use the separate **App store** entry in the main sidebar to install runtimes, databases, and host tools. See [plugin development](../../../plugin-dev.en.md) for EzPanel plugins.

## Import and manage a Compose project

1. From Docker's Compose project tab, import the Compose configuration. Check referenced environment variables, networks, named volumes, and relative paths.
2. After deployment, review services, containers, and logs in the project. Record the image versions and back up persistent data before changing the configuration.
3. Review **Upgrade preview** to compare the current and candidate images before upgrading. Follow the application's requirements for database migrations and compatibility checks.

## Troubleshoot deployment

- **Image pull failure.** Check the image name, tag, registry credentials, registry mirror, and network.
- **Host port already in use.** Check container mappings and host listeners, then choose a free port and retry.
- **Container keeps restarting.** Open container logs and check environment variables, file permissions, and dependency access. Identify named volumes and host paths before removing or recreating the container.

## Check four fields before importing

| Field | What to enter or verify |
| --- | --- |
| Project name | Choose a recognizable name. When adopting an existing project, check its original name to avoid creating a second set of containers and volumes. |
| Working directory | Select the existing directory on the server. Relative mounts and `env_file` depend on its layout. |
| Compose file | Choose an existing file or enter YAML for a new project. Review image names, ports, networks, volumes, and service dependencies. |
| Environment variables | Check which values Compose uses for substitution and which values the service receives. Review the service details after deployment. |

You can turn off **Start Project** when adding a project and start it after reviewing the configuration. When editing a running project, compare configuration versions and look for changes to image tags, volumes, and ports. If you roll back configuration, check data compatibility separately. Follow the application's recovery procedure for database migrations it has already applied.

## Diagnose container ports and persistent storage

Suppose a service maps `127.0.0.1:18080 → 80/tcp`. Its address on the host is `http://127.0.0.1:18080`, and the service listens on port 80 inside the container. If the host can reach it but the domain returns 502, check the reverse proxy. If the host also cannot reach it, check container status and logs, then verify its listen port.

- **Containers.** Identify the Compose project that owns a container. Apply service changes through that project, then verify the recreated container.
- **Images and registries.** Verify the full image name, tag, and private registry credentials before pulling. After changing a mirror, check that it can pull the image you need.
- **Networks.** For failures between containers, compare their networks and the addresses they use to connect.
- **Volumes.** Identify the named volume or host directory that holds application data. Record its actual source and back up the data before upgrading, recreating, or removing the service. Check separately which images and which persistent data a cleanup will remove.

## Containers, images, networks, volumes, and registries

| Tab | Operation and check |
| --- | --- |
| Containers | For an independent container, choose the image, name, ports, environment, networks, and mounts. Check for conflicts, then verify logs, usage, ports, and files. For a Compose-owned container, edit its service definition in the project. |
| Images | Pull by full image name and tag. Configure registry login first for private images. Verify the resulting image and tag and check for existing references before cleanup. |
| Networks | Create or inspect a network and verify its subnet and container membership. For connections between services, check their network and address. Keep existing networks until you know their dependencies. |
| Volumes | Inspect driver, mount source, and attached containers. Verify data and references before removal, and confirm the intended mount when recreating a service. |
| Registries and settings | Configure the correct registry and credentials for private images and the Docker mirror where needed. Test a pull afterwards. |

## Review project revisions and upgrade safely

Open the Compose project details and review the Compose file and environment values. Compare revisions before editing, with particular attention to image versions, variables, ports, networks, and volumes. Use the upgrade preview to review target images, then check the task log during a maintenance window.

Before rolling back configuration, verify the target version and check whether the app migrated persistent data. See [Compose service and volume recovery](restore.md#restore-a-compose-service-and-its-volumes). For host apps, runtimes, and plugins, see [Panel apps and plugins](apps.md).
