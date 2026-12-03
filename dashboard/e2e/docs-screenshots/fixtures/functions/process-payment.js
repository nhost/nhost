export default (request, response) => {
  if (
    request.method !== 'PUT' ||
    request.body?.order !== 'demo' ||
    request.body?.total !== 25
  ) {
    return response
      .status(400)
      .json({ message: 'Unexpected demo payment request' });
  }
  return response.json({ id: 'demo-transaction', state: 'approved' });
};
