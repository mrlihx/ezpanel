import { t as translate } from '../../i18n';
export function containerOwnership(
  labels: Record<string, string> | null | undefined,
  name: string,
) {
  if (labels?.['ezpanel.managed'] === 'true') {
    if (labels['ezpanel.project'] === 'true') {
      return {
        label: translate('ui.website_projects'),
        siteId:
          labels['ezpanel.project-id'] ||
          /^\/?ezpanel-site-([a-f0-9]{32})(?:-(?:previous|failed))?$/.exec(
            name,
          )?.[1],
        link: '/websites',
        action: translate('ui.go_to_website_project_settings'),
        removal: translate('ui.please_manage_or_delete_the_project_on_the'),
      };
    }
    const app =
      labels['ezpanel.database'] || /^\/?ezpanel-(.+)$/.exec(name)?.[1];
    const instance = labels['ezpanel.database']
      ? name.replace(/^\//, '').slice(`ezpanel-${app}-`.length)
      : '';
    const params = app ? new URLSearchParams({ settings: app }) : undefined;
    if (params && instance) params.set('instance', instance);
    return {
      label: translate('ui.app_store'),
      link: params ? `/apps?${params}` : '/apps',
      action: translate('ui.go_to_application_shop_settings'),
      removal: translate(
        'ui.priority_is_given_to_unloading_the_application_store',
      ),
      deleteFromAppStore: ['mysql', 'postgresql', 'mongodb', 'redis'].includes(
        app ?? '',
      ),
    };
  }
  const project = labels?.['com.docker.compose.project'];
  if (project)
    return {
      label: 'Compose',
      link: `/docker/compose/projects/${encodeURIComponent(project)}/editor`,
      action: translate('ui.go_to_the_program_editor'),
      removal: translate('ui.it_is_recommended_that_you_clear_the_layout'),
    };
  if (labels?.['com.docker.swarm.service.name'])
    return {
      label: 'Swarm',
      link: undefined,
      action: undefined,
      removal: translate('ui.please_manage_in_swarm_service_and_remove_the'),
    };
}
