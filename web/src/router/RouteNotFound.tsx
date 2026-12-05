import { t as translate } from '../i18n';
import { Button, Result } from 'antd';
import { useNavigate } from 'react-router-dom';

export default function RouteNotFound({ back = '/' }: { back?: string }) {
  const navigate = useNavigate();
  return (
    <Result
      status="404"
      title={translate('ui.page_does_not_exist')}
      extra={
        <Button type="primary" onClick={() => void navigate(back)}>
          {translate('ui.back_2')}
        </Button>
      }
    />
  );
}
